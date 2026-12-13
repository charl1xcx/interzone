package deploy

import (
	"errors"
	"testing"

	"interzone/internal/config"
)

// Changes are logged in words, passwords left out, reads not at all, and
// each server reads back only its own, newest first.
func TestAudit(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("INTERZONE_SERVER", "one")
	c := &config.Config{Domain: "example.org"}
	for _, req := range []map[string]any{
		{"op": "list"},
		{"op": "call", "method": "GET", "path": "/_synapse/admin/v2/users/x/devices"},
		{"op": "update", "user": "@a:example.org", "body": map[string]any{"password": "hunter2", "admin": true}},
		{"op": "calls", "calls": []map[string]any{{"method": "PUT", "path": "/_synapse/admin/v1/rooms/%21r%3Aexample.org/block", "body": map[string]any{"block": true}}}},
	} {
		audit(c, "admin", "admin API", auditWhat(req), nil)
	}
	audit(c, "", "playbook", actionWhat(c, Options{Action: ActionRestart}), errors.New("ssh: no route"))
	audit(c, "", "playbook", actionWhat(c, Options{Action: ActionSelfCheck}), nil)
	t.Setenv("INTERZONE_SERVER", "two")
	audit(c, "", "playbook", actionWhat(c, Options{Action: ActionBackup}), nil)

	got, err := ReadAudit("one")
	if err != nil || len(got) != 3 {
		t.Fatalf("%d entries, %v: %+v", len(got), err, got)
	}
	if got[0].What != "restarted the services" || got[0].Err != "ssh: no route" ||
		got[1].What != "blocked the room !r:example.org" ||
		got[2].What != "@a:example.org: made an admin, set a new password" || got[2].Account != "admin" || got[2].Via != "admin API" {
		t.Fatalf("%+v", got)
	}
}
