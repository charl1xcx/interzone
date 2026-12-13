package ui

import (
	"os"
	"testing"
)

// The tests keep their data (the audit log among it) out of the real data folder.
func TestMain(m *testing.M) {
	dir, _ := os.MkdirTemp("", "interzone-test")
	os.Setenv("XDG_DATA_HOME", dir)
	picturesOK = false // the same screens whatever terminal runs the tests
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
