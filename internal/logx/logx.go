// Package logx is interzone's own log: what it did, asked and ran, on
// every server, as JSON lines in the data folder, at a level the app
// can change. Passwords and tokens are never logged.
package logx

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"interzone/internal/config"
)

// Levels are the levels, lowest first, as named in the app.
var Levels = []slog.Level{slog.LevelDebug, slog.LevelInfo, slog.LevelWarn, slog.LevelError}

const maxSize = 10 << 20 // then the log moves to .1 and starts again

var (
	level slog.LevelVar
	mu    sync.Mutex
	out   *os.File
)

// File is where the log is.
func File() string { return filepath.Join(config.DataDir(), "interzone.log") }

func levelFile() string { return filepath.Join(config.Dir(), "log-level") }

// Setup makes slog's default logger write to File at the kept level
// (INTERZONE_LOG=debug|info|warn|error overrides it for a run).
func Setup() {
	level.Set(slog.LevelDebug) // everything, until L says less
	if b, err := os.ReadFile(levelFile()); err == nil {
		_ = level.UnmarshalText([]byte(strings.TrimSpace(string(b))))
	}
	if v := os.Getenv("INTERZONE_LOG"); v != "" {
		_ = level.UnmarshalText([]byte(v))
	}
	_ = os.MkdirAll(filepath.Dir(File()), 0o700)
	if st, err := os.Stat(File()); err == nil && st.Size() > maxSize {
		_ = os.Rename(File(), File()+".1")
	}
	f, err := os.OpenFile(File(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return // no log rather than no interzone
	}
	mu.Lock()
	out = f
	mu.Unlock()
	slog.SetDefault(slog.New(serverHandler{slog.NewJSONHandler(lockedWriter{}, &slog.HandlerOptions{Level: &level})}))
	http.DefaultClient.Transport = Transport(http.DefaultClient.Transport) // not DefaultTransport: code clones it as an *http.Transport
}

// Level is what's recorded: this and above.
func Level() slog.Level { return level.Level() }

// SetLevel changes what's recorded, and keeps it.
func SetLevel(l slog.Level) {
	level.Set(l)
	_ = os.MkdirAll(config.Dir(), 0o700)
	b, _ := l.MarshalText()
	_ = os.WriteFile(levelFile(), b, 0o600)
	slog.Info("log level set", "to", l.String())
}

type lockedWriter struct{}

func (lockedWriter) Write(b []byte) (int, error) {
	mu.Lock()
	defer mu.Unlock()
	if out == nil {
		return len(b), nil
	}
	return out.Write(b)
}

// serverHandler adds which server an entry is about: the active one.
type serverHandler struct{ slog.Handler }

func (h serverHandler) Handle(ctx context.Context, r slog.Record) error {
	r.AddAttrs(slog.String("server", config.Active()))
	return h.Handler.Handle(ctx, r)
}
func (h serverHandler) WithAttrs(as []slog.Attr) slog.Handler {
	return serverHandler{h.Handler.WithAttrs(as)}
}
func (h serverHandler) WithGroup(n string) slog.Handler { return serverHandler{h.Handler.WithGroup(n)} }

// Entry is a line of the log.
type Entry struct {
	At     time.Time
	Level  slog.Level
	Msg    string
	Server string
	Attrs  [][2]string // the rest, in order
}

// Read is the log's last n entries, newest first.
func Read(n int) []Entry {
	f, err := os.Open(File())
	if err != nil {
		return nil
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > 2<<20 { // the tail is enough
		_, _ = f.Seek(-2<<20, io.SeekEnd)
	}
	var all []Entry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		if e, ok := parse(sc.Bytes()); ok {
			all = append(all, e)
		}
	}
	all = all[max(0, len(all)-n):]
	slices.Reverse(all)
	return all
}

func parse(line []byte) (Entry, bool) {
	dec := json.NewDecoder(strings.NewReader(string(line)))
	dec.UseNumber()
	var raw map[string]any
	if dec.Decode(&raw) != nil {
		return Entry{}, false
	}
	var e Entry
	t, _ := raw["time"].(string)
	e.At, _ = time.Parse(time.RFC3339Nano, t)
	lv, _ := raw["level"].(string)
	if e.Level.UnmarshalText([]byte(lv)) != nil {
		return Entry{}, false
	}
	e.Msg, _ = raw["msg"].(string)
	e.Server, _ = raw["server"].(string)
	// The attributes in the line's order: decode the keys again in order.
	dec = json.NewDecoder(strings.NewReader(string(line)))
	_, _ = dec.Token()
	for dec.More() {
		k, _ := dec.Token()
		var v json.RawMessage
		_ = dec.Decode(&v)
		key, _ := k.(string)
		if key == "time" || key == "level" || key == "msg" || key == "server" {
			continue
		}
		s := string(v)
		var str string
		if json.Unmarshal(v, &str) == nil {
			s = str
		}
		e.Attrs = append(e.Attrs, [2]string{key, s})
	}
	return e, true
}
