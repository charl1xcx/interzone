package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"interzone/internal/config"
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

// milestones are the shelf's, in the order they usually come.
var milestones = []struct{ key, icon, name string }{
	{"deploy1", "◆", "first deploy"}, {"update1", "↻", "a clean update"}, {"deploy10", "✦", "ten deploys"},
	{"people100", "☺", "100 people"}, {"people1000", "☻", "1000 people"}, {"year1", "✿", "a year online"},
}

// shelf is Overview's line of milestones: those reached lit and named,
// the rest faint; "" before the first.
func shelf(w int) string {
	st, _, _ := loadCache[cheerState]("cheers")
	got, parts := 0, []string{}
	for _, m := range milestones {
		if slices.Contains(st.Shown, m.key) {
			got++
			parts = append(parts, gradient(m.icon)+" "+sMuted.Render(m.name))
		} else {
			parts = append(parts, sFaint.Render(m.icon))
		}
	}
	if got == 0 {
		return ""
	}
	return truncateANSI(sSection.Render("Shelf")+sFaint.Render(fmt.Sprintf("  %d of %d  ", got, len(milestones)))+strings.Join(parts, "  "), w)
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

// birthdayYears is how many years old the server is today: the date of
// its first good deploy come round again; 0 on any other day.
func birthdayYears(now time.Time) int {
	st, _, _ := loadCache[cheerState]("cheers")
	f := st.First.Local()
	if st.First.IsZero() || f.Month() != now.Month() || f.Day() != now.Day() || now.Year() <= f.Year() {
		return 0
	}
	return now.Year() - f.Year()
}

// birthdayCard is Overview's line on the server's birthday, "" otherwise.
func birthdayCard(now time.Time) string {
	n := birthdayYears(now)
	if n == 0 || plain {
		return ""
	}
	st, _, _ := loadCache[cheerState]("cheers")
	parts := []string{"first deployed " + st.First.Local().Format("2 January 2006")}
	if l, _, ok := loadCache[deploy.UserList]("userlist"); ok {
		people := 0
		for _, u := range l.Users {
			if u.Person() && !u.Bot && !u.Deactivated {
				people++
			}
		}
		parts = append(parts, plural(people, "person")+" here now")
	}
	if rs, _, ok := loadCache[[]deploy.Room]("rooms"); ok {
		best := -1
		for i, r := range rs {
			if r.Week > 0 && (best < 0 || r.Week > rs[best].Week) {
				best = i
			}
		}
		if best >= 0 {
			parts = append(parts, "busiest room this week: "+cmp.Or(rs[best].Name, rs[best].Alias, rs[best].ID))
		}
	}
	return gradient("✦ ") + sTitle.Render(fmt.Sprintf("Happy birthday, server: %s today", noun(n, "a year old", fmt.Sprint(n)+" years old"))) + gradient(" ✦") +
		"\n" + sMuted.Render("  "+strings.Join(parts, " · "))
}

// seasonRamp is the header's gradient for the moment: candles on the
// server's birthday, Yalda's pomegranate, Nowruz's green, frost in December, else the hour's light (rose at
// dawn, amber at dusk, blue at night, the theme's own by day); nil by
// day, with a theme chosen, or under --plain. Worked out once an hour.
var season struct {
	key  string
	ramp []string
}

func seasonRamp(now time.Time) []string {
	if plain || themeName != themes[0].name {
		return nil
	}
	key := config.Active() + now.Format(" 2006-01-02 15")
	if season.key != key {
		season.key, season.ramp = key, nil
		switch h := now.Hour(); {
		case birthdayYears(now) > 0:
			season.ramp = []string{"#FFB86B", "#FF7AB6", "#FFE66D"}
		case strings.Contains(feast(now), "yalda"): // pomegranate and candle
			season.ramp = []string{"#C81D4E", "#FF5E78", "#FFB86B"}
		case feast(now) != "": // Nowruz's sabzeh
			season.ramp = []string{"#7FE08A", "#C6F68D", "#62D6E8"}
		case now.Month() == time.December:
			season.ramp = []string{"#8EC9FF", "#E8F4FF", "#7FE0D0"}
		case h >= 5 && h < 8: // dawn
			season.ramp = []string{"#FF9AA2", "#FFB7B2", "#FFDAC1"}
		case h >= 17 && h < 20: // dusk
			season.ramp = []string{"#FF8C42", "#FF5E78", "#9D7CFF"}
		case h >= 20 || h < 5: // night
			season.ramp = []string{"#5B7CFA", "#8A6CFF", "#62D6E8"}
		}
	}
	return season.ramp
}
