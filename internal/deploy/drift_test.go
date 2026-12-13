package deploy

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"interzone/internal/config"
)

// A setting changed in interzone is pending, not a hand edit; a line
// changed in vars.yml by hand is one, which the next Update would undo.
func TestLocalDrift(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("INTERZONE_SERVER", "")
	c := config.Default()
	c.Domain, c.Homeserver = "example.com", "synapse"
	c.PlaybookDir = t.TempDir()
	if _, err := LocalDrift(c); err == nil {
		t.Error("no vars.yml, yet no error")
	}
	vars, err := renderVars(c)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(c.PlaybookDir, "inventory", "host_vars", c.HostName())
	_ = os.MkdirAll(dir, 0o700)
	if err := RecordDeploy(c, "abc123"); err != nil {
		t.Fatal(err)
	}
	// By hand: the domain line changed, and a key added.
	hand := strings.Replace(vars, "matrix_domain: 'example.com'", "matrix_domain: 'example.org'", 1) + "matrix_synapse_max_upload_size_mb: 500\n"
	if hand == vars+"matrix_synapse_max_upload_size_mb: 500\n" {
		t.Fatalf("no matrix_domain line in:\n%s", vars)
	}
	_ = os.WriteFile(filepath.Join(dir, "vars.yml"), []byte(hand), 0o600)
	c.Federation = !c.Federation
	d, err := LocalDrift(c)
	if err != nil {
		t.Fatal(err)
	}
	if d.Since.IsZero() || len(d.Pending) == 0 || !slices.Equal(d.HandEdits, []string{"matrix_domain", "matrix_synapse_max_upload_size_mb"}) {
		t.Errorf("%+v", d)
	}
	for _, k := range d.Pending {
		if slices.Contains(d.HandEdits, k) {
			t.Errorf("%s is both", k)
		}
	}
	if got := changedKeys("a: 1\nb:\n  - x\n# c\n", "a: 1\nb:\n  - y\n"); !slices.Equal(got, []string{"b"}) {
		t.Errorf("changedKeys = %v", got)
	}
}
