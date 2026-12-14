package deploy

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"interzone/internal/config"
)

// An admin call runs the script in the Synapse container straight, the
// request on stdin; when sudo can't, it's left to the playbook, and a
// container that isn't there is said as such.
func TestAdminDirect(t *testing.T) {
	bin := t.TempDir()
	stub := func(name, body string) {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	stub("sudo", `[ "$1" = -n ] && shift; exec "$@"`+"\n")
	stub("docker", `[ "$1 $2 $3 $4 $5" = "exec -i matrix-synapse python3 -c" ] || exit 9
printf '{"got": %s}\n' "$(cat)"
`)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	direct = true
	defer func() { direct = false }()
	c := config.Default()
	c.Target, c.PlaybookDir = config.Target{Mode: "local"}, t.TempDir()
	ctx := context.Background()
	if out, err := adminDirect(ctx, c, map[string]any{"op": "list"}); err != nil || !strings.Contains(out, `"op":"list"`) {
		t.Fatalf("got %q, %v", out, err)
	}
	stub("docker", "echo 'Error response from daemon: No such container: matrix-synapse' >&2; exit 1\n")
	if _, err := adminDirect(ctx, c, map[string]any{"op": "list"}); err == nil || !strings.Contains(err.Error(), "start Synapse") {
		t.Errorf("no container: %v", err)
	}
	stub("sudo", "echo 'sudo: a password is required' >&2; exit 1\n")
	if _, _, ran, _ := onServer(ctx, c, "true", ""); ran {
		t.Error("sudo failed but it counts as run")
	}
	if _, err := adminDirect(ctx, c, map[string]any{"op": "list"}); err == nil || !strings.Contains(err.Error(), "full install") {
		t.Errorf("not the playbook after sudo failed: %v", err)
	}
}
