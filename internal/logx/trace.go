package logx

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"time"
)

// Transport logs each HTTP request through rt at debug: method, address
// without its query (it may hold a token), answer and time taken.
func Transport(rt http.RoundTripper) http.RoundTripper {
	if rt == nil {
		rt = http.DefaultTransport
	}
	if _, ok := rt.(transport); ok {
		return rt
	}
	return transport{rt}
}

type transport struct{ rt http.RoundTripper }

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) {
	start := time.Now()
	resp, err := t.rt.RoundTrip(r)
	u := *r.URL
	u.RawQuery, u.User = "", nil
	attrs := []any{"method", r.Method, "url", u.String(), "took", time.Since(start).Round(time.Millisecond).String()}
	switch {
	case err != nil:
		slog.Debug("http", append(attrs, "err", err.Error())...)
	default:
		slog.Debug("http", append(attrs, "status", resp.StatusCode)...)
	}
	return resp, err
}

// Command is exec.Command, logged at debug.
func Command(name string, args ...string) *exec.Cmd {
	logCmd(name, args)
	return exec.Command(name, args...)
}

// CommandContext is exec.CommandContext, logged at debug.
func CommandContext(ctx context.Context, name string, args ...string) *exec.Cmd {
	logCmd(name, args)
	return exec.CommandContext(ctx, name, args...)
}

// logCmd notes a command to run: long arguments are scripts, which may
// carry passwords, so only their size is; addresses lose their logins.
func logCmd(name string, args []string) {
	if !slog.Default().Enabled(context.Background(), slog.LevelDebug) {
		return
	}
	shown := make([]string, len(args))
	for i, a := range args {
		switch {
		case len(a) > 120 || strings.Contains(a, "\n"):
			a = fmt.Sprintf("<script, %d bytes>", len(a))
		case strings.Contains(a, "://"):
			if u, err := url.Parse(a); err == nil && u.User != nil {
				u.User = nil
				a = u.String()
			}
		}
		shown[i] = a
	}
	slog.Debug("command", "run", name, "args", strings.Join(shown, " "))
}
