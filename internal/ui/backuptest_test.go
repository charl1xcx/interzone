package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"interzone/internal/deploy"
)

// Both ways to a backup test ask for the right dump, and a pass says what
// the backup held.
func TestBackupTestKeys(t *testing.T) {
	a := demoApp(t, 120, 36)
	installed(a)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	dump := filepath.Join(deploy.BackupDir(), "example.org-2026-12-16-0300.sql.gz")
	_ = os.MkdirAll(deploy.BackupDir(), 0o700)
	if err := os.WriteFile(dump, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	a.jump(a.index("Restore"))
	if m, ok := a.cur().update(runes("t"))().(runActionMsg); !ok || m.opts.Action != deploy.ActionTestBackup || m.opts.Backup != dump {
		t.Errorf("t on Restore: %+v", m)
	}
	a.jump(a.index("Backups"))
	if m, ok := a.cur().update(tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl})().(runActionMsg); !ok || m.opts.Action != deploy.ActionTestBackup || m.opts.Backup != "" {
		t.Errorf("ctrl+t on Backups: %+v", m)
	}
	ds := newDeployScreen()
	ds.cfg, ds.opts, ds.finished = a.cfg, deploy.Options{Action: deploy.ActionTestBackup}, true
	ds.result = &deploy.Result{Tested: &deploy.BackupTest{File: "x.sql.gz", Databases: 2, Tables: 9, Users: 14, Rooms: 1}}
	if got := ansi.Strip(ds.resultView(100)); !strings.Contains(got, "14 accounts, 1 room in 2 databases, 9 tables") {
		t.Errorf("summary: %s", got)
	}
}
