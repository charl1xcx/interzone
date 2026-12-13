package logx

import (
	"log/slog"
	"testing"
)

// What's logged reads back newest first, with its attributes in order,
// and only at or above the level kept, which survives a restart.
func TestLog(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("INTERZONE_LOG", "")
	Setup()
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
	level.Set(slog.LevelInfo)
	Setup()
	if Level() != slog.LevelDebug {
		t.Errorf("level not kept: %v", Level())
	}
}
