package logx

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// What's logged reads back newest first, with its attributes in order,
// and only at or above the level kept, which survives a restart.
func TestLog(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("INTERZONE_LOG", "")
	Setup()
	if Level() != slog.LevelDebug {
		t.Errorf("records %v at first, not everything", Level())
	}
	level.Set(slog.LevelInfo)
	slog.Debug("hidden")
	slog.Info("first", "step", "playbook", "n", 3)
	slog.Error("second", "err", "boom")
	SetLevel(slog.LevelDebug)
	slog.Debug("third")
	got := Read(10)
	if len(got) != 4 || got[0].Msg != "third" || got[1].Msg != "log level set" || got[2].Msg != "second" || got[3].Msg != "first" {
		t.Fatalf("%+v", got)
	}
	if got[2].Level != slog.LevelError || len(got[3].Attrs) != 2 || got[3].Attrs[0] != [2]string{"step", "playbook"} || got[3].Attrs[1] != [2]string{"n", "3"} {
		t.Errorf("%+v %+v", got[2], got[3])
	}
	SetLevel(slog.LevelWarn)
	level.Set(slog.LevelDebug)
	Setup()
	if Level() != slog.LevelWarn {
		t.Errorf("level not kept: %v", Level())
	}
}

// HTTP requests and commands are logged without tokens, logins or scripts.
func TestTrace(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("INTERZONE_LOG", "debug")
	Setup()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(418) }))
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/x?access_token=SECRET")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	_ = Command("git", "clone", "https://bob:SECRET@example.org/r.git")
	_ = Command("sh", "-c", "echo SECRET\nexit 0")
	var all []string
	for _, e := range Read(10) {
		line := e.Msg
		for _, a := range e.Attrs {
			line += " " + a[0] + "=" + a[1]
		}
		all = append(all, line)
	}
	got := strings.Join(all, "\n")
	for _, want := range []string{"http method=GET url=" + srv.URL + "/x", "status=418", "command run=git args=clone https://example.org/r.git", "command run=sh args=-c <script, 18 bytes>"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "SECRET") {
		t.Errorf("a secret is logged:\n%s", got)
	}
}
