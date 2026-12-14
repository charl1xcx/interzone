package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"interzone/internal/deploy"
	"interzone/internal/geo"
)

// countryFilter is Federations' countries marked with c: +1 only these,
// -1 hidden.
type countryFilter map[string]int

// keeps is whether a server in country cc is shown.
func (f countryFilter) keeps(cc string) bool {
	if f[cc] < 0 {
		return false
	}
	for _, v := range f {
		if v > 0 {
			return f[cc] > 0
		}
	}
	return true
}

// String is the filter as kept in saved views: "DE NL -US".
func (f countryFilter) String() string {
	var out []string
	for cc, v := range f {
		out = append(out, map[bool]string{true: "", false: "-"}[v > 0]+cc)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func parseCountries(s string) countryFilter {
	f := countryFilter{}
	for _, w := range strings.Fields(s) {
		if cc, out := strings.CutPrefix(w, "-"); out {
			f[cc] = -1
		} else {
			f[w] = 1
		}
	}
	return f
}

// chip is the filter for the side's chip: "DE NL" shown, "not US" hidden.
func (f countryFilter) chip() string {
	var in, out []string
	for cc, v := range f {
		if v > 0 {
			in = append(in, cc)
		} else {
			out = append(out, cc)
		}
	}
	slices.Sort(in)
	slices.Sort(out)
	s := strings.Join(in, " ")
	if len(out) > 0 {
		s = strings.TrimSpace(s + " not " + strings.Join(out, " "))
	}
	return s
}

// countryPick is c's search over the countries Federations' servers are in.
type countryPick struct {
	on  bool
	in  textinput.Model
	sel int
}

func newCountryPick() countryPick {
	in := textinput.New()
	in.Prompt = sAccent.Render("› ")
	in.Placeholder = "a country or its code"
	inputStyles(&in, lipgloss.NewStyle(), lipgloss.NewStyle(), sFaint)
	return countryPick{in: in}
}

var countryPickKeys = [][2]string{{"↑↓", "choose"}, {"space", "only"}, {"tab", "hide"}, {"ctrl+r", "clear"}, {"enter", "done"}}

// found are the countries with servers matching what's typed, the most
// servers first, with their counts.
func (s *fedScreen) countriesFound() ([]string, map[string]int) {
	n := map[string]int{}
	for _, r := range s.fed.Servers {
		n[fedCountry(r)]++
	}
	q := strings.ToLower(strings.TrimSpace(s.cpick.in.Value()))
	var out []string
	for cc := range n {
		if q == "" || strings.Contains(strings.ToLower(cc+" "+geo.CountryName(cc)), q) {
			out = append(out, cc)
		}
	}
	slices.SortFunc(out, func(a, b string) int { return cmp.Or(cmp.Compare(n[b], n[a]), cmp.Compare(a, b)) })
	return out, n
}

func (s *fedScreen) countryKey(k tea.KeyPressMsg) tea.Cmd {
	found, _ := s.countriesFound()
	mark := func(v int) {
		if len(found) == 0 {
			return
		}
		cc := found[min(s.cpick.sel, len(found)-1)]
		if s.countries[cc] == v {
			delete(s.countries, cc)
		} else {
			s.countries[cc] = v
		}
		s.cursor = 0
	}
	switch k.String() {
	case "enter", "esc":
		s.cpick.on = false
		s.cpick.in.Blur()
	case "up":
		s.cpick.sel = max(0, s.cpick.sel-1)
	case "down":
		s.cpick.sel = min(max(0, len(found)-1), s.cpick.sel+1)
	case "space":
		mark(1)
	case "tab":
		mark(-1)
	case "ctrl+r":
		clear(s.countries)
		s.cursor = 0
	default:
		var cmd tea.Cmd
		s.cpick.in, cmd = s.cpick.in.Update(k)
		s.cpick.sel = 0
		return cmd
	}
	return nil
}

// countryRows are c's search, in place of the list, h rows at most.
func (s *fedScreen) countryRows(w, h int) []string {
	rows := []string{sectionHeading("Countries", w), s.cpick.in.View()}
	found, n := s.countriesFound()
	top := max(0, min(s.cpick.sel-(h-4)/2, len(found)-(h-3)))
	for i := top; i < len(found) && len(rows) < h-1; i++ {
		cc := found[i]
		box := sFaint.Render("[ ]")
		switch s.countries[cc] {
		case 1:
			box = sAccent.Render("[✓]")
		case -1:
			box = lipgloss.NewStyle().Foreground(cRed).Render("[✗]")
		}
		name := geo.CountryName(cc)
		if cc == "?" {
			name = "unknown"
		}
		l := box + " " + name + sFaint.Render(fmt.Sprintf(" %s · %d", cc, n[cc]))
		if i == s.cpick.sel {
			l = box + " " + sAccent.Render("› "+name) + sFaint.Render(fmt.Sprintf(" %s · %d", cc, n[cc]))
		}
		rows = append(rows, truncate(l, w))
	}
	if len(found) == 0 {
		rows = append(rows, sFaint.Render("no servers there"))
	}
	return append(rows, truncate(sFaint.Render("space: only these · tab: hide · ctrl+r: clear"), w))
}

// mapClickCountry is the country a click on the map ("mapc:<row>:<col>")
// is over, "" if none or it isn't one.
func mapClickCountry(id string) string {
	var row, col int
	if _, err := fmt.Sscanf(id, "mapc:%d:%d", &row, &col); err != nil || lastMap == nil {
		return ""
	}
	return lastMap.countryAt(col, row)
}

// routeOf is the way to a server over the cables, from where this one is.
func (s *fedScreen) routeOf(r deploy.FedServer) ([]routePt, bool) {
	to, ok := locate(r.Addr)
	if !ok {
		return nil, false
	}
	from := [2]float64{iranLon, iranLat}
	if s.place != nil {
		from = [2]float64{s.place.Lon, s.place.Lat}
	} else if p, ok := locate(s.fed.Self); ok {
		from = [2]float64{p.Lon, p.Lat}
	}
	return cableRoute(from, [2]float64{to.Lon, to.Lat}), true
}

// cutNext cuts the first cable on the way to r, to see where it would go
// then; with none left, every cable is mended. It says what changed.
func (s *fedScreen) cutNext(r deploy.FedServer) string {
	route, ok := s.routeOf(r)
	if !ok {
		return "✗ " + r.Name + " can't be placed"
	}
	was, names := routeKm(route)
	if len(names) == 0 {
		cutCable("")
		return "✓ Every cable mended"
	}
	cutCable(names[0])
	route, _ = s.routeOf(r)
	now, _ := routeKm(route)
	return fmt.Sprintf("✂ %s cut: the way to %s is %.0f km, was %.0f · K cuts the next", names[0], r.Name, now, was)
}

const lapseSecs, lapseSpan = 20, 7 * 24 * time.Hour

// lapseAt is the time T's time-lapse shows now: the last week in 20
// seconds, the servers met appearing as they were first seen.
func (s *fedScreen) lapseAt(now time.Time) (time.Time, bool) {
	gone := now.Sub(s.lapse).Seconds() / lapseSecs
	if s.lapse.IsZero() || gone >= 1 {
		return now, false
	}
	return now.Add(-lapseSpan + time.Duration(gone*float64(lapseSpan))), true
}
