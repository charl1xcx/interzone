package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"interzone/internal/deploy"
)

// Each milestone is told once; --plain tells none.
func TestCheers(t *testing.T) {
	demoApp(t, 100, 30)
	var said []string
	for range 10 {
		if l := deployCheer(); l != "" {
			said = append(said, ansi.Strip(l))
		}
	}
	if len(said) != 3 || !strings.Contains(said[0], "first deploy") || !strings.Contains(said[2], "Ten deploys") {
		t.Errorf("deploys: %q", said)
	}
	users := make([]deploy.MatrixUser, 120)
	for i := range users {
		users[i].ID = "@p" + string(rune('a'+i%26)) + ":example.org"
	}
	if peopleCheer(users) == "" || peopleCheer(users) != "" {
		t.Error("the 100th person: once")
	}
	if openCheer() != "" {
		t.Error("a year online, after a day")
	}
	st, _, _ := loadCache[cheerState]("cheers")
	st.First = time.Now().Add(-366 * 24 * time.Hour)
	saveCache("cheers", st)
	plain = true
	defer func() { plain = false }()
	if openCheer() != "" {
		t.Error("--plain cheers")
	}
}

func TestGreeting(t *testing.T) {
	for h, want := range map[int]string{2: "Up late.", 9: "Morning.", 14: "Afternoon.", 21: "Evening."} {
		if g := greeting(time.Date(2026, 1, 1, h, 0, 0, 0, time.Local)); g != want {
			t.Errorf("%d: %q", h, g)
		}
	}
	st := sinceState{prev: time.Now().Add(-3 * time.Hour)}
	if c := ansi.Strip(st.card(80)); !strings.Contains(c, "Nothing new since 3h ago, all healthy.") {
		t.Errorf("quiet card %q", c)
	}
}
