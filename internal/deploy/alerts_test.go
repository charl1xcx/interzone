package deploy

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"interzone/internal/config"
)

// The alert script sends once when problems appear, nothing while they
// stay the same, and once when they're gone.
func TestAlertsScript(t *testing.T) {
	if strings.Contains(alertsScript, "{{") || strings.Contains(alertsScript, "{%") || strings.Contains(alertsScript, "{#") {
		t.Fatal("the script has Jinja markers Ansible would template")
	}
	for _, bin := range []string{"bash", "python3"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " isn't installed")
		}
	}
	dir := t.TempDir()
	stub := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, "bin", name), []byte("#!/bin/bash\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.MkdirAll(filepath.Join(dir, "bin"), 0o755)
	sent := filepath.Join(dir, "sent")
	stub("systemctl", `[ -f "$IZ_DIR/failing" ] && echo "matrix-synapse.service loaded failed failed Synapse"; true`)
	stub("df", `echo "Filesystem 1024-blocks Used Available Capacity Mounted"; echo "/dev/sda 100 50 50 50% /"`)
	stub("curl", `for a; do [ "$a" = '%{http_code}' ] && { [ -f "$IZ_DIR/failing" ] && echo 000 || echo 401; exit 0; }; done
for a; do [ "$a" = --resolve ] && { [ -f "$IZ_DIR/failing" ] && exit 22; exit 0; }; done
for a; do [ "$a" = @- ] && { cat >> "$IZ_DIR/sent"; echo >> "$IZ_DIR/sent"; exit 0; }; done
printf '%s\n' "${@: -2:1}" >> "$IZ_DIR/sent"`)
	env := filepath.Join(dir, "env")
	_ = os.WriteFile(env, []byte("IZ_DOMAIN=example.org\nIZ_HOST=matrix.example.org\nIZ_SCHEME=http\nIZ_PORT=80\nIZ_URL=https://ntfy.example/t\nIZ_JSON=false\nIZ_MIRRORS=https://reg.example/v2/\n"), 0o600)
	script := filepath.Join(dir, "interzone-alerts")
	_ = os.WriteFile(script, []byte(alertsScript), 0o755)

	run := func(args ...string) string {
		cmd := exec.Command("bash", append([]string{script}, args...)...)
		cmd.Env = append(os.Environ(), "PATH="+filepath.Join(dir, "bin")+":"+os.Getenv("PATH"), "IZ_DIR="+dir,
			"IZ_ENV="+env, "IZ_STATE="+filepath.Join(dir, "state"), "IZ_NEWS="+filepath.Join(dir, "news"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		b, _ := os.ReadFile(sent)
		_ = os.Remove(sent)
		return string(b)
	}
	if got := run(); got != "" {
		t.Errorf("all fine at first, yet sent %q", got)
	}
	_ = os.WriteFile(filepath.Join(dir, "failing"), nil, 0o644)
	got := run()
	if !strings.Contains(got, "matrix-synapse.service has failed") || !strings.Contains(got, "http://matrix.example.org doesn't answer") ||
		!strings.Contains(got, "the mirror https://reg.example/v2/ doesn't answer") {
		t.Errorf("problems sent as %q", got)
	}
	if got := run(); got != "" {
		t.Errorf("the same problems were sent again: %q", got)
	}
	_ = os.Remove(filepath.Join(dir, "failing"))
	if got := run(); !strings.Contains(got, "fine again") {
		t.Errorf("recovery sent as %q", got)
	}

	// Abuse: what the database finds is told, asked with this server's domain.
	stub("docker", `[[ " $* " == *" dom=example.org "* ]] && grep -q "joined 15 or more rooms" && echo "@spam:example.org invited 20 or more people in the last hour"; true`)
	_ = os.WriteFile(env, []byte("IZ_DOMAIN=example.org\nIZ_HOST=matrix.example.org\nIZ_SCHEME=http\nIZ_PORT=80\nIZ_URL=https://ntfy.example/t\nIZ_JSON=false\nIZ_ABUSE=true\n"), 0o600)
	if got := run(); !strings.Contains(got, "@spam:example.org invited 20 or more people") || !strings.Contains(got, `f to \"new in a day\"`) && !strings.Contains(got, `f to "new in a day"`) {
		t.Errorf("abuse sent as %q", got)
	}
	_ = os.WriteFile(env, []byte("IZ_DOMAIN=example.org\nIZ_HOST=matrix.example.org\nIZ_SCHEME=http\nIZ_PORT=80\nIZ_URL=https://ntfy.example/t\nIZ_JSON=false\n"), 0o600)
	if got := run(); !strings.Contains(got, "fine again") {
		t.Errorf("abuse off, yet %q", got)
	}

	// A day after the last look, new changelog entries are sent, this
	// server's first, and only once.
	stub("git", `[ "$1" = clone ] && exit 0
printf '# 2026-10-28\n\n## Something about Jitsi\n\nOther.\n\n## Bridges: see [docs](docs/configuring-playbook-bridge-mautrix-telegram.md)\n\n## Old one\n'`)
	news := filepath.Join(dir, "news")
	_ = os.WriteFile(news, []byte("Old one\n"), 0o644)
	_ = os.Chtimes(news, time.Now().Add(-25*time.Hour), time.Now().Add(-25*time.Hour))
	_ = os.WriteFile(env, []byte("IZ_DOMAIN=example.org\nIZ_HOST=matrix.example.org\nIZ_SCHEME=http\nIZ_PORT=80\nIZ_URL=https://ntfy.example/t\nIZ_JSON=false\n"+
		"IZ_PLAYBOOK=https://git.example/mdad\nIZ_HOMESERVER=Synapse\nIZ_WATCH=configuring-playbook-bridge-mautrix-telegram.md\n"), 0o600)
	got = run()
	if !strings.Contains(got, "2 new") || !strings.Contains(got, "★ Bridges: see docs\n• Something about Jitsi") {
		t.Errorf("news sent as %q", got)
	}
	if got := run(); got != "" {
		t.Errorf("news sent again: %q", got)
	}
	_ = os.WriteFile(env, []byte("IZ_DOMAIN=example.org\nIZ_HOST=matrix.example.org\nIZ_SCHEME=http\nIZ_PORT=80\nIZ_URL=https://hook.example/x\nIZ_JSON=true\n"), 0o600)
	if got := run("test"); !strings.Contains(got, `"text": "interzone alerts are on for example.org`) {
		t.Errorf("JSON test message sent as %q", got)
	}

	// To a Matrix room: joined by its alias, then a formatted message.
	var paths []string
	var msg map[string]string
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.EscapedPath()+" "+r.Header.Get("Authorization"))
		if r.Method == "PUT" {
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &msg)
		}
		_, _ = io.WriteString(w, `{"room_id": "!abc:example.org", "event_id": "$e"}`)
	}))
	defer hs.Close()
	_ = os.WriteFile(env, []byte("IZ_DOMAIN=example.org\nIZ_HOST=matrix.example.org\nIZ_SCHEME=http\nIZ_PORT=80\nIZ_URL=\nIZ_JSON=false\n"+
		"IZ_MATRIX=true\nIZ_MATRIX_HS="+hs.URL+"\nIZ_MATRIX_ROOM='#alerts:example.org'\nIZ_MATRIX_TOKEN=sekrit\n"), 0o600)
	t.Setenv("no_proxy", "127.0.0.1")
	_ = os.WriteFile(filepath.Join(dir, "failing"), nil, 0o644)
	run()
	if len(paths) != 2 || paths[0] != "POST /_matrix/client/v3/join/%23alerts%3Aexample.org Bearer sekrit" ||
		!strings.HasPrefix(paths[1], "PUT /_matrix/client/v3/rooms/%21abc%3Aexample.org/send/m.room.message/interzone") {
		t.Fatalf("Matrix requests: %q", paths)
	}
	f := msg["formatted_body"]
	if msg["format"] != "org.matrix.custom.html" || !strings.HasPrefix(f, `<h4><font data-mx-color="#e5484d"`) ||
		!strings.Contains(f, "<li>matrix-synapse.service has failed</li>") || !strings.Contains(f, "doesn&#x27;t answer") ||
		!strings.Contains(msg["body"], "• matrix-synapse.service has failed") {
		t.Errorf("Matrix message: %q", msg)
	}
}

func TestAlertsProblem(t *testing.T) {
	ok := config.Alerts{Matrix: true, Homeserver: "https://matrix.example.org", Room: "#alerts:example.org", Token: "t"}
	if p := AlertsProblem(ok); p != "" {
		t.Error(p)
	}
	for _, bad := range []config.Alerts{{URL: "ntfy.sh/x"}, {Matrix: true, Homeserver: "matrix.example.org", Room: "#a:b", Token: "t"},
		{Matrix: true, Homeserver: "https://m.example", Room: "alerts", Token: "t"}, {Matrix: true, Homeserver: "https://m.example", Room: "!a:b"}} {
		if AlertsProblem(bad) == "" {
			t.Errorf("%+v passed", bad)
		}
	}
}

// Traffic alerts: a sender far above its usual rate, and other servers
// falling silent. Reports: the first run takes the figures, the next due
// one sends them beside it.
func TestAlertsTrafficAndReport(t *testing.T) {
	for _, bin := range []string{"bash", "python3"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " isn't installed")
		}
	}
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "bin"), 0o755)
	_ = os.MkdirAll(filepath.Join(dir, "backups"), 0o755)
	stub := func(name, body string) {
		_ = os.WriteFile(filepath.Join(dir, "bin", name), []byte("#!/bin/bash\n"+body), 0o755)
	}
	stub("systemctl", "true")
	stub("curl", `for a; do [ "$a" = '%{http_code}' ] && { echo 401; exit 0; }; [ "$a" = --resolve ] && exit 0; done
printf '%s\n' "${@: -2:1}" >> "$IZ_DIR/sent"`)
	stub("df", `echo "Filesystem 1024-blocks Used Available Capacity Mounted"; echo "/dev/sda 100 50 50 $(cat "$IZ_DIR/disk" 2>/dev/null || echo 50)% /"`)
	stub("journalctl", `cat "$IZ_DIR/journal" 2>/dev/null; echo "-- cursor: c1"`)
	stub("docker", `echo "10|3|1|5|40|2|1000000000|2000|3000"`)
	env := filepath.Join(dir, "env")
	_ = os.WriteFile(env, []byte("IZ_DOMAIN=example.org\nIZ_HOST=matrix.example.org\nIZ_SCHEME=http\nIZ_PORT=80\nIZ_URL=https://ntfy.example/t\nIZ_JSON=false\n"+
		"IZ_TRAFFIC=true\nIZ_REPORT=weekly\nIZ_BACKUPS="+filepath.Join(dir, "backups")+"\n"), 0o600)
	script := filepath.Join(dir, "interzone-alerts")
	_ = os.WriteFile(script, []byte(alertsScript), 0o755)
	tstate, rstate := filepath.Join(dir, "traffic"), filepath.Join(dir, "report")
	run := func() string {
		cmd := exec.Command("bash", script)
		cmd.Env = append(os.Environ(), "PATH="+filepath.Join(dir, "bin")+":"+os.Getenv("PATH"), "IZ_DIR="+dir, "IZ_ENV="+env,
			"IZ_STATE="+filepath.Join(dir, "state"), "IZ_NEWS="+filepath.Join(dir, "news"), "IZ_TSTATE="+tstate, "IZ_RSTATE="+rstate)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		b, _ := os.ReadFile(filepath.Join(dir, "sent"))
		_ = os.Remove(filepath.Join(dir, "sent"))
		return string(b)
	}
	journal := func(who string, n int) {
		var b strings.Builder
		for range n {
			b.WriteString("1765533603.000000 vps matrix-synapse[7]: 2026-12-12 10:00:03,123 - synapse.access.http.8008 - 465 - INFO - GET-12 - 203.0.113.9 - 8008 - {" + who + "} Processed request: 0.002sec 2B 200 \"GET /x HTTP/1.1\" \"x\" [0 dbevts]\n")
		}
		_ = os.WriteFile(filepath.Join(dir, "journal"), []byte(b.String()), 0o644)
	}
	journal("@alice:example.org", 3)
	if got := run(); got != "" {
		t.Errorf("first run sent %q", got)
	}
	if _, err := os.Stat(rstate); err != nil {
		t.Error("the first report's figures weren't kept")
	}
	journal("@alice:example.org", 200)
	if got := run(); !strings.Contains(got, "unusually many requests from @alice:example.org") {
		t.Errorf("a burst sent as %q", got)
	}
	journal("matrix.org", 2)
	if got := run(); !strings.Contains(got, "fine again") {
		t.Errorf("the burst ending sent as %q", got)
	}

	// Other servers went quiet a while ago, after talking steadily.
	var st map[string]any
	b, _ := os.ReadFile(tstate)
	_ = json.Unmarshal(b, &st)
	st["fed"], st["quiet_since"] = 20.0, float64(time.Now().Add(-20*time.Minute).Unix())
	b, _ = json.Marshal(st)
	_ = os.WriteFile(tstate, b, 0o644)
	journal("@alice:example.org", 1)
	if got := run(); !strings.Contains(got, "no requests from other servers") {
		t.Errorf("silence sent as %q", got)
	}

	// A week later, the report.
	old := time.Now().Add(-8 * 24 * time.Hour)
	_ = os.Chtimes(rstate, old, old)
	_ = os.WriteFile(filepath.Join(dir, "disk"), []byte("57"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "backups", "2026-12-01-0300.sql.gz"), nil, 0o644)
	_ = os.Chtimes(filepath.Join(dir, "backups", "2026-12-01-0300.sql.gz"), old, old)
	got := run()
	for _, want := range []string{"Weekly report for example.org", "• People: 10 accounts, 3 active, 1 new", "• Federation: 40 servers, 2 failing",
		"• Requests: 202 from people, 2 from other servers", "• Database 1.0 GB", "• Disk /: 57% full (+7 points)", "★ Last backup: 8 days ago"} {
		if !strings.Contains(got, want) {
			t.Errorf("report lacks %q:\n%s", want, got)
		}
	}
	if got := run(); strings.Contains(got, "report") {
		t.Errorf("report sent twice: %q", got)
	}
}
