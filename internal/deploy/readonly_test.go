package deploy

import (
	"context"
	"errors"
	"testing"

	"interzone/internal/config"
)

// Read-only refuses changes, by admin call, MAS or run, and lets reads by.
func TestReadOnly(t *testing.T) {
	ReadOnly = true
	defer func() { ReadOnly = false }()
	c := &config.Config{Homeserver: "dendrite"}
	if _, err := adminCall(context.Background(), c, &AdminLogin{}, map[string]any{"op": "update", "user": "@a:x", "body": map[string]any{"admin": true}}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("a change went by: %v", err)
	}
	if _, err := adminCall(context.Background(), c, &AdminLogin{}, map[string]any{"op": "list"}); errors.Is(err, ErrReadOnly) {
		t.Error("a read was refused")
	}
	if _, err := masRun(context.Background(), c, false, "lock-user", "a"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("a MAS change went by: %v", err)
	}
	ev := <-Start(context.Background(), c, Options{Action: ActionRestart})
	if !errors.Is(ev.Err, ErrReadOnly) {
		t.Errorf("a run went: %+v", ev)
	}
}
