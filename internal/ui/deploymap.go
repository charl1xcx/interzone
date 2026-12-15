package ui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
)

// ── Deploy's subway map ────────────────────────────────────────────
//
// While a run goes, each Ansible role it reaches becomes a station on a
// line winding down the screen, its track coloured by what the role sets
// up: the server's core, a bridge, a bot, the host. The train rolls into
// the station working now; a failed one is a red ✗, and a click on it
// says why under the map.

type metro struct {
	roles  []string // in the order the run reached them
	state  map[string]stepState
	errs   map[string]string
	picked string // the failed station clicked last
}

func (m *metro) reset() { *m = metro{state: map[string]stepState{}, errs: map[string]string{}} }

// roleOf is the role an Ansible task is in, "" for the playbook's own.
func roleOf(task string) string {
	role, _, ok := strings.Cut(task, " : ")
	if !ok {
		return ""
	}
	return strings.TrimSpace(role)
}

// arrive notes a task starting: its role's station is the working one.
func (m *metro) arrive(task string) {
	r := roleOf(task)
	if r == "" {
		return
	}
	if m.state == nil {
		m.reset()
	}
	for _, o := range m.roles {
		if o != r && m.state[o] == active {
			m.state[o] = done
		}
	}
	if _, seen := m.state[r]; !seen {
		m.roles = append(m.roles, r)
	}
	if m.state[r] != failed {
		m.state[r] = active
	}
}

// fail marks the station of the task that failed, and keeps why.
func (m *metro) fail(task, why string) {
	m.arrive(task)
	if r := roleOf(task); r != "" {
		m.state[r], m.errs[r] = failed, why
	}
}

// end is the run over: no station is working.
func (m *metro) end() {
	for r, st := range m.state {
		if st == active {
			m.state[r] = done
		}
	}
}

// roleLine is the line a role's station is on, and its colour.
func roleLine(role string) (string, color.Color) {
	r := strings.ToLower(role)
	has := func(parts ...string) bool {
		for _, p := range parts {
			if strings.Contains(r, p) {
				return true
			}
		}
		return false
	}
	switch {
	case has("bridge", "mautrix", "puppet", "appservice"):
		return "bridges", cPink
	case has("bot"):
		return "bots", cAmber
	case has("matrix", "synapse", "postgres", "traefik", "element", "coturn", "nginx", "conduit", "dendrite", "tuwunel", "continuwuity"):
		return "core", cPurple
	}
	return "host", cMint
}

// roleLabel is a role's name as a station's: its last part, without the
// matrix- and devture- every role has, cut to n.
func roleLabel(role string, n int) string {
	r := role[strings.LastIndexAny(role, "/.")+1:]
	for _, p := range []string{"matrix-bridge-", "matrix-bot-", "matrix-client-", "matrix-", "devture-"} {
		if s, ok := strings.CutPrefix(r, p); ok && s != "" {
			r = s
			break
		}
	}
	return truncate(r, n)
}

// stopW is a station and the track to the next, in cells.
const stopW = 14

type mcell struct {
	r     rune
	c, bg color.Color
	bold  bool
	id    string
}

// view is the map w wide, up to rows rows of stations (each a track line
// and a name line), then a line naming the lines and, after a click on a
// failed station, why it failed. Too many stations: the latest.
func (m *metro) view(w, rows int, running bool) []string {
	per := (w - 4) / stopW
	if len(m.roles) < 2 || per < 2 || rows < 1 {
		return nil
	}
	shown, earlier := m.roles, 0
	if len(shown) > per*rows {
		earlier = len(shown) - per*rows
		shown = shown[earlier:]
	}
	var out []string
	nrows := (len(shown) + per - 1) / per
	for r := range nrows {
		row := shown[r*per : min(len(shown), (r+1)*per)]
		track, names := make([]mcell, w), make([]mcell, w)
		for i := range w {
			track[i], names[i] = mcell{r: ' '}, mcell{r: ' '}
		}
		put := func(line []mcell, x int, c mcell) {
			if x >= 0 && x < w {
				line[x] = c
			}
		}
		rtl := r%2 == 1 // the rows wind: every other one runs right to left
		at := func(i int) int {
			if rtl { // half a stop in from the edge: room for the names
				return w - 3 - stopW/2 - i*stopW
			}
			return 2 + stopW/2 + i*stopW
		}
		rail := func(from, to int, c color.Color) { // solid track between two columns
			for x := min(from, to); x <= max(from, to); x++ {
				put(track, x, mcell{r: '━', c: c})
			}
		}
		_, first := roleLine(row[0])
		switch {
		case r > 0 && rtl: // down from the row above, on the right
			put(track, w-2, mcell{r: '┛', c: first})
			rail(w-3, at(0)+1, first)
		case r > 0:
			put(track, 1, mcell{r: '┗', c: first})
			rail(2, at(0)-1, first)
		case earlier > 0:
			put(track, 1, mcell{r: '…', c: cFaint})
			rail(2, at(0)-1, first)
		}
		for i := 1; i < len(row); i++ { // the track first, the stations over it
			_, c := roleLine(row[i])
			rail(at(i-1), at(i), c)
		}
		for i, role := range row {
			_, c := roleLine(role)
			x := at(i)
			st := mcell{r: '●', c: c}
			switch m.state[role] {
			case active:
				st = mcell{r: '◉', c: cPink, bold: true}
				if running && i > 0 { // the train, rolling in from the last stop
					from, to := at(i-1), x
					step := 1
					if rtl {
						step = -1
					}
					if n := (to - from) * step; n > 1 {
						glyph := map[bool]rune{false: '▸', true: '◂'}[rtl]
						put(track, from+step*(1+int(animT())%(n-1)), mcell{r: glyph, c: cPink, bold: true})
					}
				}
			case failed:
				st = mcell{r: '✗', c: cRed, bold: true, id: "metro:" + role}
			}
			put(track, x, st)
			label, lc := roleLabel(role, stopW-2), color.Color(cMuted)
			switch m.state[role] {
			case active:
				lc = cText
			case failed:
				lc = cRed
			}
			for j, ch := range []rune(label) {
				put(names, x-len([]rune(label))/2+j, mcell{r: ch, c: lc, id: st.id})
			}
		}
		last := at(len(row) - 1)
		switch {
		case r < nrows-1: // on round the bend to the next row
			_, next := roleLine(shown[(r+1)*per])
			if rtl {
				rail(last-1, 2, next)
				put(track, 1, mcell{r: '┏', c: next})
				put(names, 1, mcell{r: '┃', c: next})
			} else {
				rail(last+1, w-3, next)
				put(track, w-2, mcell{r: '┓', c: next})
				put(names, w-2, mcell{r: '┃', c: next})
			}
		case running: // the line goes on, not yet built
			for k := 1; k <= 4; k++ {
				x := last + k
				if rtl {
					x = last - k
				}
				put(track, x, mcell{r: '╌', c: cFaint})
			}
		}
		out = append(out, cellLine(track), cellLine(names))
	}
	var legend []string
	seen := map[string]bool{}
	for _, role := range m.roles {
		if name, c := roleLine(role); !seen[name] {
			seen[name] = true
			legend = append(legend, lipgloss.NewStyle().Foreground(c).Render("━━")+sMuted.Render(" "+name))
		}
	}
	foot := "  " + strings.Join(legend, "   ")
	if earlier > 0 {
		foot += sFaint.Render("   · " + plural(earlier, "earlier stop"))
	}
	out = append(out, foot)
	if why := m.errs[m.picked]; why != "" {
		out = append(out, "  "+sBad.Render("✗ "+roleLabel(m.picked, 40)+": ")+sMuted.Render(truncate(why, max(10, w-len(m.picked)-8))))
	} else if len(m.errs) > 0 {
		out = append(out, sFaint.Render("  a click on a ✗ says what went wrong there"))
	}
	return out
}

// cellLine draws cells, a style a run of alike ones, the runs with an id
// clickable.
//
// Neighbours with the same id are one mark whatever their colours: each
// mark costs the frame's scan the whole frame again.
func cellLine(cells []mcell) string {
	var b strings.Builder
	for i := 0; i < len(cells); {
		j := i
		for j < len(cells) && cells[j].id == cells[i].id {
			j++
		}
		s := cellRuns(cells[i:j])
		if id := cells[i].id; id != "" {
			s = mark(id, s)
		}
		b.WriteString(s)
		i = j
	}
	return b.String()
}

// cellRuns draws cells, a style for each run of one colour.
func cellRuns(cells []mcell) string {
	var b strings.Builder
	for i := 0; i < len(cells); {
		j := i
		var run strings.Builder
		for j < len(cells) && cells[j].c == cells[i].c && cells[j].bg == cells[i].bg && cells[j].bold == cells[i].bold {
			run.WriteRune(cells[j].r)
			j++
		}
		s := run.String()
		if c := cells[i]; c.c != nil || c.bg != nil {
			st := lipgloss.NewStyle().Bold(c.bold)
			if c.c != nil {
				st = st.Foreground(c.c)
			}
			if c.bg != nil {
				st = st.Background(c.bg)
			}
			s = st.Render(s)
		}
		b.WriteString(s)
		i = j
	}
	return b.String()
}
