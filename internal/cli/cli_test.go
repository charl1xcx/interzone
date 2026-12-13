package cli

import (
	"flag"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestParseInterspersed(t *testing.T) {
	for _, tc := range []struct {
		args []string
		yes  bool
		pos  []string
	}{
		{[]string{"--yes", "dump.sql"}, true, []string{"dump.sql"}},
		{[]string{"dump.sql", "--yes"}, true, []string{"dump.sql"}},
		{[]string{"a", "-yes", "b"}, true, []string{"a", "b"}},
		{[]string{"dump.sql"}, false, []string{"dump.sql"}},
		{[]string{"--", "-yes"}, false, []string{"-yes"}},
		{[]string{"a", "--", "-yes"}, false, []string{"a", "-yes"}},
		{nil, false, nil},
	} {
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		yes := fs.Bool("yes", false, "")
		parse(fs, tc.args)
		if *yes != tc.yes || !slices.Equal(fs.Args(), tc.pos) {
			t.Errorf("parse(%q): yes=%v args=%q, want %v %q", tc.args, *yes, fs.Args(), tc.yes, tc.pos)
		}
	}
}

func TestDesktop(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dir)
	if err := Desktop(nil); err != nil {
		t.Fatal(err)
	}
	entry, err := os.ReadFile(filepath.Join(dir, "applications/interzone.desktop"))
	if err != nil || !strings.Contains(string(entry), "Icon=interzone") || !strings.Contains(string(entry), "Terminal=true") {
		t.Fatalf("entry %q, %v", entry, err)
	}
	for _, n := range iconSizes {
		f, err := os.Open(filepath.Join(dir, fmt.Sprintf("icons/hicolor/%dx%d/apps/interzone.png", n, n)))
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := png.DecodeConfig(f)
		f.Close()
		if err != nil || cfg.Width != n || cfg.Height != n {
			t.Errorf("%d: %+v %v", n, cfg, err)
		}
	}
}
