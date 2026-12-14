package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"interzone/internal/deploy"
)

// The Dashboard's heartbeat: nothing before two checks, then a beat for
// each answer and a count of those that got none.
func TestHeartbeatCard(t *testing.T) {
	demoApp(t, 120, 40)
	if heartCard(100, true) != "" {
		t.Fatal("a heartbeat with no checks")
	}
	for i := range 12 {
		notePulse(&deploy.Health{Up: i != 7, Took: time.Duration(100+i*10) * time.Millisecond})
	}
	got := ansi.Strip(heartCard(100, true))
	for _, want := range []string{"Heartbeat", "the last 12", "now 210ms", "1 missed", "fastest 100ms, slowest 210ms"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	trace := ansi.Strip(ecgTrace(pulses, 96, true))
	if strings.Count(trace, "\n") != ecgRows-1 || !strings.ContainsAny(strings.Split(trace, "\n")[0], "⠁⠂⠄⡀⠈⠐⠠⢀⢰⠰⢠⢐⡸⡰") {
		t.Errorf("no spikes reach the top:\n%s", trace)
	}
	for range pulsesKept {
		notePulse(&deploy.Health{Up: true, Took: time.Millisecond})
	}
	if len(pulses) != pulsesKept {
		t.Errorf("%d checks kept", len(pulses))
	}
}
