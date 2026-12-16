package deploy

import (
	"os/exec"
	"strings"
	"testing"
)

func TestParseBackupTest(t *testing.T) {
	got, err := parseBackupTest("noise\n2026-12-16-0300.sql.gz|2|187|14|52\n")
	if err != nil || *got != (BackupTest{File: "2026-12-16-0300.sql.gz", Databases: 2, Tables: 187, Users: 14, Rooms: 52}) {
		t.Fatalf("%+v %v", got, err)
	}
	for _, bad := range []string{"", "a|b", "f|1|2|x|3"} {
		if _, err := parseBackupTest(bad); err == nil {
			t.Errorf("%q passed as a finished test", bad)
		}
	}
}

// shellOK checks a server script's syntax and that it survives the quoting.
func shellOK(t *testing.T, script string) {
	t.Helper()
	if out, err := exec.Command("sh", "-n", "-c", script).CombinedOutput(); err != nil {
		t.Errorf("%v: %s", err, out)
	}
	if out, err := exec.Command("sh", "-c", "printf %s "+shellQuote(script)).Output(); err != nil || string(out) != script {
		t.Errorf("the quoting changes it: %v", err)
	}
}

func TestBackupTestScript(t *testing.T) {
	shellOK(t, backupTestScript)
	if strings.Contains(backupTestScript, "docker exec matrix-postgres") || !strings.Contains(backupTestScript, "--network none") {
		t.Error("the test must stay away from the real database")
	}
}
