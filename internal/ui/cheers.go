package ui

import (
	"slices"
	"time"

	"interzone/internal/deploy"
)

// ── Small celebrations ─────────────────────────────────────────────
//
// A milestone gets one line in the status bar, once for each server, and
// it's gone at the next key: the first deploy and the tenth, the first
// clean update, the 100th and 1000th person, a year online. --plain has
// none.

type cheerState struct {
	Shown   []string
	Deploys int       // good installs and updates
	First   time.Time // the first good one
}

// cheerMsg puts a celebration in the status bar.
type cheerMsg string

// cheer is a milestone's line, or "" when it was told before.
func cheer(key, text string) string {
	st, _, _ := loadCache[cheerState]("cheers")
	if plain || slices.Contains(st.Shown, key) {
		return ""
	}
	st.Shown = append(st.Shown, key)
	saveCache("cheers", st)
	return gradient("✦ ") + sTitle.Render(text) + gradient(" ✦")
}

// deployCheer counts a good install or update and tells its milestone.
func deployCheer() string {
	st, _, _ := loadCache[cheerState]("cheers")
	st.Deploys++
	if st.First.IsZero() {
		st.First = time.Now()
	}
	saveCache("cheers", st)
	switch st.Deploys {
	case 1:
		return cheer("deploy1", "Your first deploy. Welcome to your own Matrix server")
	case 2:
		return cheer("update1", "First update, and nothing failed")
	case 10:
		return cheer("deploy10", "Ten deploys without a hitch")
	}
	return ""
}

// openCheer is a year online, told once on opening.
func openCheer() string {
	st, _, _ := loadCache[cheerState]("cheers")
	if st.First.IsZero() || time.Since(st.First) < 365*24*time.Hour {
		return ""
	}
	return cheer("year1", "A year online. Happy birthday, server")
}

// peopleCheer tells the 100th and 1000th person.
func peopleCheer(users []deploy.MatrixUser) string {
	n := 0
	for _, u := range users {
		if u.Person() && !u.Bot {
			n++
		}
	}
	switch {
	case n >= 1000:
		return cheer("people1000", "A thousand people call this server home")
	case n >= 100:
		return cheer("people100", "A hundred people on your server")
	}
	return ""
}
