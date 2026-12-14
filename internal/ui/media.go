package ui

import (
	"cmp"
	"context"
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── Manage › Media ─────────────────────────────────────────────────
//
// What the media store holds: this server's uploads, by who uploaded
// them, and the copies of other servers' files, by where they're from,
// with how much nobody has opened lately. p deletes cached copies nobody
// opened for a while (they're fetched again if someone does), o this
// server's own old uploads; on an uploader, q quarantines their files and
// x deletes them. Synapse only; it signs in as Users does.

type mediaMsg struct {
	server string
	gen    int
	use    *deploy.MediaUse
	token  string
	err    error
}

func (mediaMsg) owner() string { return "Media" }

type mediaOpMsg struct {
	info, token string
	err         error
}

func (mediaOpMsg) owner() string { return "Media" }

type mediaScreen struct {
	cfg     *config.Config
	server  string
	use     *deploy.MediaUse
	servers bool // tab: the list is servers, not uploaders
	sortBy  int  // s: mediaSorts
	rev     bool // S: sortBy the other way round
	find    searchBox
	cursor  int
	form    *form
	confirm string          // "purge", "old" or "delete" with a form; "quarantine" with y
	picked  map[string]bool // space: uploaders marked for q and x
	narrow  bool

	busy bool
	gen  int
	err  error
	info string
	spin spinner.Model
}

func newMediaScreen() *mediaScreen {
	return &mediaScreen{spin: newSpinner(), find: newSearchBox("person or server…")}
}

func (s *mediaScreen) tool()         {}
func (s *mediaScreen) name() string  { return "Media" }
func (s *mediaScreen) title() string { return "Media on " + s.cfg.Domain }
func (s *mediaScreen) typing() bool  { return s.find.on || s.form != nil && s.form.typing() }
func (s *mediaScreen) handlesEsc() bool {
	return s.form != nil || s.confirm != "" || s.find.active() || len(s.picked) > 0
}

// owners are the marked uploaders, or else the one under the cursor.
func (s *mediaScreen) owners() []deploy.MediaOwner {
	var out []deploy.MediaOwner
	if s.use != nil {
		for _, u := range s.use.Users {
			if s.picked[u.Name] {
				out = append(out, u)
			}
		}
	}
	if u, ok := s.uploader(); ok && len(out) == 0 {
		out = append(out, u)
	}
	return out
}

// ownersLabel is "the 12 files @bob uploaded" or "the 40 files 3 people uploaded".
func ownersLabel(us []deploy.MediaOwner) string {
	n := 0
	for _, u := range us {
		n += u.Count
	}
	return fmt.Sprintf("the %s %s uploaded", plural(n, "file"), ownersWho(us))
}

// ownersWho is "@bob" or "3 people".
func ownersWho(us []deploy.MediaOwner) string {
	var names []string
	for _, u := range us {
		names = append(names, u.Name)
	}
	return some(names, "people")
}

// eachOwner runs fn for each, adding up the files.
func eachOwner(us []deploy.MediaOwner, fn func(ctx context.Context, c *config.Config, l *deploy.AdminLogin, id string) (int, error)) func(ctx context.Context, c *config.Config, l *deploy.AdminLogin) (int, error) {
	return func(ctx context.Context, c *config.Config, l *deploy.AdminLogin) (int, error) {
		total := 0
		for _, u := range us {
			n, err := fn(ctx, c, l, u.Name)
			total += n
			if err != nil {
				return total, err
			}
		}
		return total, nil
	}
}
func (s *mediaScreen) leave(*config.Config) {
	saveViewPrefs(map[string]int{"media.servers": map[bool]int{true: 1}[s.servers], "media.sort": s.sortBy, "media.rev": map[bool]int{true: 1}[s.rev]})
}
func (s *mediaScreen) setCompact(on bool) { s.narrow = on }
func (s *mediaScreen) activeForm() *form  { return s.form }

func (s *mediaScreen) keys() [][2]string {
	switch {
	case s.form != nil:
		return [][2]string{{"enter", "do it"}, {"esc", "cancel"}}
	case s.confirm != "":
		return [][2]string{{"y", "quarantine"}, {"esc", "cancel"}}
	case s.find.on:
		return s.find.keys()
	}
	keys := [][2]string{{"↑↓", "select"}, {"/", "search"}, {"tab", map[bool]string{true: "uploaders", false: "servers"}[s.servers]}}
	if s.find.active() {
		keys = append(keys, s.find.keys()...)
	}
	if n := len(s.picked); n > 0 {
		keys = append(keys, [2]string{"q", fmt.Sprintf("quarantine the %d marked one's files", n)}, [2]string{"x", "delete them"}, [2]string{"esc", "unmark all"})
	} else if _, ok := s.uploader(); ok {
		keys = append(keys, [2]string{"q", "quarantine their files"}, [2]string{"x", "delete their files"})
	}
	if u, ok := s.uploader(); ok {
		keys = append(keys, [2]string{"space", map[bool]string{true: "unmark", false: "mark"}[s.picked[u.Name]]})
	}
	keys = append(keys, [2]string{"s", "sort: " + s.sortCol(mediaSorts[(s.sortBy+1)%len(mediaSorts)])})
	return append(keys, [2]string{"p", "clear cached copies"}, [2]string{"o", "delete old uploads"}, [2]string{"r", "reload"})
}

func (s *mediaScreen) enter(c *config.Config) tea.Cmd {
	s.cfg = c
	s.form, s.confirm, s.info = nil, "", ""
	if srv := config.Active(); srv != s.server {
		s.server, s.use, s.cursor = srv, nil, 0
		s.find.in.SetValue("")
		p := viewPrefs()
		s.servers, s.sortBy = p["media.servers"] == 1, pref(p, "media.sort", len(mediaSorts))
		s.rev = p["media.rev"] == 1
		if use, at, ok := loadCache[deploy.MediaUse]("media"); ok {
			s.use = &use // shown while the fresh one loads
			known(s.name(), at)
		}
	}
	if c.Homeserver != "synapse" || s.use != nil && fresh(s.name()) {
		return nil
	}
	return s.reload()
}

func (s *mediaScreen) login() deploy.AdminLogin {
	return deploy.AdminLogin{User: s.cfg.AdminUser, Password: s.cfg.AdminPassword, Token: s.cfg.AdminToken}
}

func (s *mediaScreen) saveToken(t string) {
	if t != "" && s.cfg.AdminToken != t {
		s.cfg.AdminToken = t
		_ = s.cfg.Save()
	}
}

func (s *mediaScreen) reload() tea.Cmd {
	s.busy, s.err = true, nil
	s.gen++
	cfg, login, srv, gen := *s.cfg.Clone(), s.login(), s.server, s.gen
	return tea.Batch(s.spin.Tick, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		use, err := deploy.ReadMedia(ctx, &cfg, &login)
		return mediaMsg{srv, gen, use, login.Token, err}
	})
}

// do runs a change, saying how many files it dealt with, then reloads.
func (s *mediaScreen) do(info string, fn func(ctx context.Context, c *config.Config, login *deploy.AdminLogin) (int, error)) tea.Cmd {
	s.busy, s.err, s.info = true, nil, ""
	changeStarted(s.name())
	cfg, login := *s.cfg.Clone(), s.login()
	return tea.Batch(s.spin.Tick, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		n, err := fn(ctx, &cfg, &login)
		return mediaOpMsg{fmt.Sprintf(info, plural(n, "file")), login.Token, err}
	})
}

func (s *mediaScreen) rows() []deploy.MediaOwner {
	if s.use == nil {
		return nil
	}
	rows := s.use.Users
	if s.servers {
		rows = s.use.Servers
	}
	rows = slices.Clone(rows)
	slices.SortStableFunc(rows, func(a, b deploy.MediaOwner) int {
		switch mediaSorts[s.sortBy] {
		case "name":
			return textOrder(a.Name, b.Name)
		case "files":
			return cmp.Compare(b.Count, a.Count)
		case "last":
			return timeOrder(a.Last, b.Last)
		case "average":
			return cmp.Compare(b.Bytes/int64(max(1, b.Count)), a.Bytes/int64(max(1, a.Count)))
		}
		return cmp.Compare(b.Bytes, a.Bytes)
	})
	if s.rev {
		slices.Reverse(rows)
	}
	return filter(&s.find, rows, func(r deploy.MediaOwner) []string { return []string{r.Name} })
}

// uploader is the uploader under the cursor, when the list is of them.
func (s *mediaScreen) uploader() (deploy.MediaOwner, bool) {
	rows := s.rows()
	if s.servers || s.cursor < 0 || s.cursor >= len(rows) {
		return deploy.MediaOwner{}, false
	}
	return rows[s.cursor], true
}

func daysField(def, help string) *field {
	f := textField("days", "Not opened for", def, def, help)
	f.required = true
	return f
}

func sureField() *field {
	f := textField("sure", "Type delete to confirm", "", "", "")
	f.required = true
	return f
}

// submit does what the form asks.
func (s *mediaScreen) submit() tea.Cmd {
	days := 0
	if s.confirm != "delete" {
		var err error
		days, err = strconv.Atoi(strings.TrimSpace(s.form.value("days")))
		if err != nil || days < 1 {
			s.err = fmt.Errorf("days should be a whole number above 0")
			return nil
		}
	}
	if s.confirm != "purge" && strings.TrimSpace(strings.ToLower(s.form.value("sure"))) != "delete" {
		s.err = fmt.Errorf("type the word delete, or press esc")
		return nil
	}
	before := time.Now().AddDate(0, 0, -days)
	what := s.confirm
	s.form, s.confirm = nil, ""
	switch what {
	case "purge":
		return s.do(fmt.Sprintf("cleared %%s cached from other servers, not opened for %d days", days),
			func(ctx context.Context, c *config.Config, l *deploy.AdminLogin) (int, error) {
				return deploy.PurgeRemoteMedia(ctx, c, l, before)
			})
	case "old":
		return hold(s.name(), "Deleting old uploads", func() tea.Cmd {
			return s.do(fmt.Sprintf("deleted %%s uploaded here, not opened for %d days", days),
				func(ctx context.Context, c *config.Config, l *deploy.AdminLogin) (int, error) {
					return deploy.DeleteOldUploads(ctx, c, l, before)
				})
		})
	}
	us := s.owners()
	if len(us) == 0 {
		return nil
	}
	s.picked = nil
	label := ownersLabel(us)
	return hold(s.name(), "Deleting "+label, func() tea.Cmd {
		return s.do("deleted %s "+strings.ReplaceAll(ownersWho(us), "%", "%%")+" uploaded", eachOwner(us, deploy.DeleteUserMedia))
	})
}

func (s *mediaScreen) update(msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case mediaMsg:
		if m.server != s.server || m.gen != s.gen {
			return nil
		}
		s.busy, s.err = false, m.err
		s.saveToken(m.token)
		if m.err == nil {
			noteFetched(s.name())
			s.use = m.use
			saveCache("media", *m.use)
			s.cursor = min(s.cursor, max(0, len(s.rows())-1))
		}
		return nil
	case mediaOpMsg:
		s.busy = false
		s.saveToken(m.token)
		if m.err != nil {
			s.err = m.err
			return nil
		}
		s.info = "✓ " + m.info
		return s.reload()
	case spinner.TickMsg:
		return spinning(s.busy, &s.spin, m)
	case formDoneMsg:
		if s.form != nil {
			return s.submit()
		}
		return nil
	}
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		cmd, _ := s.find.update(msg)
		return cmd
	}
	if s.form == nil && s.confirm == "" && s.use != nil {
		if cmd, used := s.find.update(msg); used {
			s.cursor = min(s.cursor, max(0, len(s.rows())-1))
			return cmd
		}
	}
	if s.form != nil {
		if k.String() == "esc" {
			s.form, s.err, s.confirm = nil, nil, ""
			return nil
		}
		return s.form.Update(msg)
	}
	if s.confirm == "quarantine" {
		us := s.owners()
		s.confirm = ""
		if k.String() == "y" && len(us) > 0 {
			s.picked = nil
			return s.do("quarantined %s "+strings.ReplaceAll(ownersWho(us), "%", "%%")+" uploaded", eachOwner(us, deploy.QuarantineUserMedia))
		}
		return nil
	}
	s.cursor = cursorKey(k.String(), s.cursor, len(s.rows()))
	if k.String() == "tab" {
		s.servers, s.cursor = !s.servers, 0
		return nil
	}
	if s.busy || s.cfg.Homeserver != "synapse" {
		return nil
	}
	_, isUser := s.uploader()
	switch k.String() {
	case "r":
		return s.reload()
	case "s":
		s.sortBy, s.rev = (s.sortBy+1)%len(mediaSorts), false
	case "S":
		s.rev = !s.rev
	case "p":
		s.err, s.info, s.confirm = nil, "", "purge"
		s.form = newForm(daysField("30", "Copies of other servers' files nobody here opened since are deleted; they're fetched again if someone does."))
	case "o":
		s.err, s.info, s.confirm = nil, "", "old"
		s.form = newForm(daysField("365", "Files uploaded here that nobody opened since are deleted for good, avatars kept."), sureField())
	case "space":
		if u, ok := s.uploader(); ok {
			if s.picked == nil {
				s.picked = map[string]bool{}
			}
			if s.picked[u.Name] = !s.picked[u.Name]; !s.picked[u.Name] {
				delete(s.picked, u.Name)
			}
			s.cursor = min(s.cursor+1, len(s.rows())-1)
		}
	case "esc":
		s.picked = nil
	case "q":
		if isUser {
			s.err, s.info, s.confirm = nil, "", "quarantine"
		}
	case "x":
		if isUser {
			s.err, s.info, s.confirm = nil, "", "delete"
			s.form = newForm(sureField())
		}
	}
	return nil
}

func (s *mediaScreen) click(id string) (tea.Cmd, bool) {
	if s.form != nil || s.confirm != "" || s.busy {
		return nil, false
	}
	if id == "col:share" {
		id = "col:size" // the bar is the size
	}
	if again, ok := sortClick(id, mediaSorts, s.sortCol, &s.sortBy); ok {
		k := map[bool]string{false: "s", true: "S"}[again]
		return s.update(tea.KeyPressMsg{Code: rune(k[0]), Text: k}), true
	}
	return listClick(id, &s.cursor, len(s.rows()), s.update)
}

func (s *mediaScreen) view(w, h int) string {
	if s.cfg.Homeserver != "synapse" {
		return sMuted.Width(min(w, 70)).Render("Media figures come from Synapse's database, and this server runs " + homeserverName(s.cfg.Homeserver) + ".")
	}
	if s.form != nil {
		head := ""
		switch s.confirm {
		case "purge":
			head = sSub.Render("Clear cached copies of other servers' files")
		case "old":
			head = confirmView(w, sWarn.Render("Delete old files uploaded here?"), sSub.Render("They're gone for good: messages linking to them show nothing."))
		case "delete":
			head = confirmView(w, sWarn.Render("Delete "+ownersLabel(s.owners())+"?"),
				sSub.Render("They're gone for good, avatars included. This can't be undone."))
		}
		if s.err != nil {
			head += "\n" + sBad.Render("✗ "+s.err.Error())
		}
		return head + "\n\n" + s.form.View(w, h-4)
	}
	foot := s.footer(w)
	if s.use == nil {
		return foot
	}
	u := s.use
	ages := func(label string, a deploy.MediaAges) string {
		out := sMuted.Render(fmt.Sprintf("%-15s", label)) + sTitle.Render(humanBytes(a.Bytes)) + sMuted.Render(" in "+plural(a.Count, "file"))
		if a.Idle90 > 0 {
			out += sMuted.Render(" · ") + sWarn.Render(humanBytes(a.Idle90)) + sMuted.Render(" unopened 90 days")
		}
		return truncate(out, w)
	}
	top := []string{
		ages("Uploaded here", u.Local),
		ages("Cached copies", u.Remote),
	}
	if u.Quarantined > 0 {
		top = append(top, truncate(sMuted.Render(fmt.Sprintf("%-15s", "Quarantined"))+sTitle.Render(plural(u.Quarantined, "file")), w))
	}
	tabs := func(on bool, k, label string) string {
		if on {
			return sAccent.Render("▸ " + label)
		}
		return mark("key:"+k, sMuted.Render("  "+label))
	}
	tabRow := tabs(!s.servers, "tab", fmt.Sprintf("Uploaders (%d)", len(u.Users))) + "   " + tabs(s.servers, "tab", fmt.Sprintf("Cached from (%d)", len(u.Servers)))
	acts := mark("key:p", keyChip("p")+sMuted.Render(" clear cached")) + "  " + mark("key:o", keyChip("o")+sMuted.Render(" delete old uploads"))
	wide := w >= 80
	if wide {
		line, chip := tabRow+"   "+acts, s.find.chip(w)
		if lipgloss.Width(line+chip)+3 <= w {
			top = append(top, "", line+"   "+chip, "")
		} else {
			top = append(top, "", line, chip, "")
		}
	} else {
		top = append(top, "", acts, "", tabRow, s.find.chip(w), "")
	}
	listH := max(3, h-len(top)-lipgloss.Height(foot)-2)
	rows := s.rows()
	var most int64 = 1
	for _, r := range rows {
		most = max(most, r.Bytes)
	}
	all := s.allCols()
	all[3].off = !wide // the bar needs the room, unless C asked for it
	lw, tmW := w, 0
	if w >= 110 && !s.narrow && len(rows) > 1 { // the treemap beside the list
		tmW = clampInt(w*38/100, 34, 64)
		lw = w - tmW - 2
		all[3].off = true // the tiles show the share
	}
	sorted := s.sortCol(mediaSorts[s.sortBy])
	cols := shownCols(s.name(), lw-colGap, sorted, all...)
	row := func(i int) []string {
		c := mediaCells(rows[i], most)
		if !s.servers && s.picked[rows[i].Name] {
			c[0] = sAccent.Render("✓ " + rows[i].Name)
		}
		return c
	}
	list := sMuted.Render("Nothing here.")
	if s.find.in.Value() != "" {
		list = sMuted.Render("Nothing matches " + strings.TrimSpace(s.find.in.Value()) + ".")
	}
	if u, ok := s.uploader(); ok && !u.Last.IsZero() {
		listH--
		foot = sFaint.Render(truncate(u.Name+" last uploaded "+u.Last.Format("2006-01-02")+" · q quarantines their files, x deletes them", w)) + "\n" + foot
	}
	if len(rows) > 0 {
		list = tableView(cols, sortedTitle(sorted, s.rev), len(rows), row, s.cursor, listH, lw, func(i int) string { return "row:" + fmt.Sprint(i) })
	}
	if tmW > 0 && len(rows) > 0 {
		items := make([]tmItem, len(rows))
		for i, r := range rows {
			items[i] = tmItem{r.Name, r.Bytes, i}
		}
		lines := strings.Split(list, "\n")
		tiles := treemap(items, tmW, max(len(lines), min(listH, 12)), s.cursor)
		for len(lines) < len(tiles) {
			lines = append(lines, "")
		}
		for i := range lines {
			lines[i] += strings.Repeat(" ", max(0, lw-ansi.StringWidth(lines[i]))) + "  "
			if i < len(tiles) {
				lines[i] += tiles[i]
			}
		}
		list = strings.Join(lines, "\n")
	}
	out := strings.Join(top, "\n") + "\n" + list
	if foot != "" {
		out += "\n\n" + foot
	}
	return out
}

// barOf is a bar f (0 to 1) of w cells.
func barOf(f float64, w int) string {
	n := int(f*float64(w) + 0.5)
	return sAccent.Render(strings.Repeat("▰", n)) + sFaint.Render(strings.Repeat("▱", w-n))
}

func (s *mediaScreen) footer(w int) string {
	switch {
	case s.busy && s.use == nil:
		return s.spin.View() + sMuted.Render(" adding up the media store…")
	case s.busy:
		return s.spin.View() + sMuted.Render(" talking to Synapse on the server…")
	case s.err != nil:
		out := sBad.Render("✗ " + s.err.Error())
		if _, bad := s.err.(deploy.ErrAdminLogin); bad || s.cfg.AdminUser == "" {
			out += "\n" + sMuted.Render("Sign in on Users first; Media uses the same admin account.")
		}
		return out
	case s.confirm == "quarantine":
		return confirmView(w, sWarn.Render("Quarantine "+ownersLabel(s.owners())+"?"),
			sSub.Render("Nobody can download them any more; an admin can release them."), "", confirmKeys("y", "quarantine"))
	case s.info != "":
		return sGood.Render(s.info)
	}
	return ""
}

// mediaCells are a row's cells, most the biggest's bytes for its bar.
func mediaCells(r deploy.MediaOwner, most int64) []string {
	last := sFaint.Render("–")
	if !r.Last.IsZero() {
		last = sMuted.Render(r.Last.Format("2006-01-02"))
	}
	return []string{r.Name, sTitle.Render(humanBytes(r.Bytes)), sMuted.Render(fmt.Sprint(r.Count)), barOf(float64(r.Bytes)/float64(max(1, most)), 10),
		last, sMuted.Render(humanBytes(r.Bytes / int64(max(1, r.Count))))}
}

// exportRows are the uploaders or servers as searched and sorted, for E;
// the share is a percentage of the biggest.
func (s *mediaScreen) exportRows() [][]string {
	rows := s.rows()
	var most int64 = 1
	for _, r := range rows {
		most = max(most, r.Bytes)
	}
	var out [][]string
	for _, r := range rows {
		c := mediaCells(r, most)
		c[3] = fmt.Sprintf("%.0f%%", 100*float64(r.Bytes)/float64(most))
		out = append(out, c)
	}
	return out
}

// mediaSorts are what s orders the list by, the biggest first at first.
var mediaSorts = []string{"size", "files", "last", "average", "name"}

// sortCol is the column a sort lights, named for the tab.
func (s *mediaScreen) sortCol(sort string) string {
	all := s.allCols()
	return map[string]string{"name": all[0].title, "last": all[4].title}[sort] + map[bool]string{true: sort}[sort != "name" && sort != "last"]
}

// allCols are the list's columns, the first whose files they are.
func (s *mediaScreen) allCols() []col {
	who, last := "uploader", "last upload"
	if s.servers {
		who, last = "server", "last opened"
	}
	return []col{{title: who}, {title: "size", w: 9, right: true}, {title: "files", w: 7, right: true}, {title: "share", w: 10},
		{title: last, w: 11, off: true}, {title: "average", w: 9, right: true, off: true}}
}
