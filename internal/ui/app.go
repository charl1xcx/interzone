// Package ui is the bubbletea front-end: a step-by-step wizard that ends in
// a live deployment view.
package ui

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

type screen interface {
	name() string // short name for the stepper
	title() string
	enter(c *config.Config) tea.Cmd
	leave(c *config.Config)
	update(msg tea.Msg) tea.Cmd
	view(w, h int) string
	keys() [][2]string
	typing() bool // printable keys go to an input
}

// toolScreen marks screens reached from Manage; esc returns there.
type toolScreen interface{ tool() }

// pager screens have more than one page in their step; nextPage moves on
// within the screen and reports false on its last page.
type pager interface{ nextPage() (tea.Cmd, bool) }

// escHandler screens use esc themselves (to close an editor or a
// confirmation) while handlesEsc reports true.
type escHandler interface{ handlesEsc() bool }

type navMsg int

func nav(dir int) tea.Cmd { return func() tea.Msg { return navMsg(dir) } }

type App struct {
	cfg     *config.Config
	loaded  bool
	screens []screen
	step    int
	w, h    int
	status  string

	deployBack  int // where esc leads from the Deploy screen
	mirrorsBack int // and from Mirrors

	simple        bool                 // Simple mode: Home's tiles, no menu; ctrl+g switches
	sideCollapsed bool                 // the left menu is folded to its icon rail
	sideOpen      map[sideSection]bool // which of its sections are unfolded
	groupShut     map[string]bool      // which groups inside them are folded
	sideTop       int                  // the first menu line the sidebar shows
	sideWheeled   bool                 // the wheel set sideTop, not where you are
	layout        string               // auto, compact or wide (layout.go)
	menuOpen      bool                 // the compact layout shows the menu
	sheetOpen     bool                 // the compact layout lists every key (⋯)
	sheetWhy      string               // opened by this key, which does nothing here
	pop           popup                // a right click's menu
	undo          undoBar              // the change u undoes now (undobar.go)
	beats         []time.Duration      // the header check's last answer times (health.go)
	dragging      bool                 // the scrollbar's thumb is held (mouse.go)
	lastKey       time.Time            // the header's colours drift once it's a while ago (anim.go)
	noting        string               // the person or room the ctrl+k box writes a note on (marks.go)
	copyAt        struct {             // Y's last copy, so the next press takes the next form (qol.go)
		id string
		n  int
		at time.Time
	}
	dragY         int          // and the bar's top line
	globeX        int          // where a drag turning the globe was, -1 none yet
	split         bool         // |: the last screen beside this one
	bootAt        time.Time    // when it started, for the boot screen; zero once a key's pressed
	recording     *[]recipeKey // a recipe's keys, while one's recorded (recipes.go)
	replaying     bool
	gotoOpen      bool            // ctrl+k's go-to box is up (goto.go)
	colsOpen      bool            // C's column picker is up (colpick.go)
	saidOpen      bool            // alt+m's messages are up (msglog.go)
	hover         string          // what the mouse rests on is (hover.go)
	lastView      tea.View        // the frame drawn last, for a move that changes nothing
	timing        frameTiming     // ctrl+f: how long frames take, shown in the header
	heading       int             // 1 down the list, -1 up: the way the cursor last moved (ahead)
	footerMemo    drawnOnce       // the key hints, drawn again as they change
	sideMemo      drawnOnce       // the menu's box around its lines
	sameView      bool            // the next View is lastView again
	drawnAt       time.Time       // when lastView was drawn
	redrawSet     bool            // a redrawMsg is on its way
	background    map[string]bool // screens loading ahead, results not back yet (prefetch.go)
	fetchLater    []string        // to load ahead once Users has signed in
	news          *deploy.Release // this version's notes, up on its first start (whatsnew.go)
	views         viewsPick       // V's saved views (views.go)
	colsCur       int
	tabs          []string   // Manage screens opened, by name (tabs.go)
	trail         []int      // screens gone through, for alt+← (tabs.go)
	retracing     bool       // alt+← is going back: not a step to note
	ahead         []int      // screens alt+← went back from, for alt+→ (qol.go)
	forwarding    bool       // alt+→ is going forward: ahead stays
	away          bool       // the terminal isn't looked at (qol.go)
	wasRunning    bool       // a run was going at the last message
	resting       string     // the row whose details come once the cursor rests (picture.go)
	rec, last     lastAction // the keys since the list last had them; those that made the last change (repeat.go)
	gotoIn        textinput.Model
	gotoSel       int
	gotoFind      []gotoEntry // people and rooms, as Users and Rooms last loaded them
	gotoServers   bool        // alt+s: the box lists servers only (switcher.go)
	serverHealth  map[string]*deploy.Health
	lastScreen    map[string]string   // each server's screen when it was left
	serverTabs    map[string][]string // and its tabs
	menuTop       int                 // how far the compact menu is scrolled
	sideFocus     bool                // the wide layout's keys are on the sidebar (menukeys.go)
	menuSel       string              // the menu entry selected from the keyboard
	menuKeys      bool                // the selection is shown: the menu was reached by key
	menuCols      int                 // tiles across in the compact menu, as last drawn
	menuFollow    bool                // scroll the compact menu to the selection
	menuFocusLine int                 // the selection's line in the compact menu, or -1

	health    *deploy.Health       // the header's dot (health.go)
	shown     map[string][2]string // each screen's error and note when last logged
	healthGen int
	animOn    bool // a frame tick is on its way (anim.go)
}

// localMirror is set once this machine is found running interzone-mirror's
// IPFS node: a deploy here uses it instead of starting its own.
var localMirror atomic.Bool

// findLocalMirror looks for that node; tests replace it, so this machine's
// containers don't change what they draw.
var findLocalMirror = deploy.LocalMirrorNode

// mirrorNodeHere says a target in this mode is this machine, running the
// mirror's node.
func mirrorNodeHere(mode string) bool { return mode != "ssh" && localMirror.Load() }

func New(cfg *config.Config, loaded bool) *App {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if findLocalMirror(ctx) != "" {
			localMirror.Store(true)
		}
	}()
	zone.NewGlobal()
	changing, held, tipsSeen = map[string]time.Time{}, nil, nil
	loadTheme()
	deploy.Backfill(cfg)
	a := &App{cfg: cfg, loaded: loaded, sideCollapsed: loadSidebarCollapsed(), layout: loadLayout(), globeX: -1}
	a.sideOpen, a.groupShut = loadSideOpen()
	a.screens = []screen{
		&welcomeScreen{loaded: loaded},
		newServerScreen(),
		&homeserverScreen{},
		newComponentsScreen(),
		&settingsScreen{},
		newReviewScreen(),
		newDeployScreen(),
		newManageScreen(), // not a wizard step: reached from Welcome
		// Reached from Manage:
		newTuningScreen(),
		newMaintenanceScreen(),
		newUpdatesScreen(),
		newHistoryScreen(),
		newRestoreScreen(),
		newBackupsScreen(),
		newAlertsScreen(),
		newUsersScreen(),
		newRoomsScreen(),
		newSpacesScreen(),
		newFedScreen(),
		newLiveScreen(),
		newMediaScreen(),
		newReportsScreen(),
		newOutsideScreen(),
		newReachScreen(),
		newTokensScreen(),
		newDashboardScreen(),
		newTrendsScreen(),
		newAuditScreen(),
		newLogsScreen(),
		newDriftScreen(),
		newServersScreen(),
		newMigrateScreen(),
		newMirrorsScreen(), // its own sidebar section
		newProbeScreen(),   // so is this
		newHostScreen(),    // and this
		newHomeScreen(),    // Simple mode's start
		newPeopleScreen(),  // and its screens
		newSimpleRoomsScreen(),
		newSimpleUpdatesScreen(),
		newSimpleBackupsScreen(),
		newSimpleHealthScreen(),
		&simpleHelpScreen{},
	}
	a.deployBack = a.index("Review")
	if cfg.Installed() || cfg.APIOnly {
		a.step = a.index("Manage") // esc still leads to Welcome
	}
	if a.simple = loadSimple(); a.simple {
		a.step = a.index("Home")
	}
	a.openSection(a.section())
	return a
}

func (a *App) index(name string) int {
	for i, s := range a.screens {
		if s.name() == name {
			return i
		}
	}
	return 0
}

// wizard is the screens shown in the stepper, Welcome and Manage excluded.
func (a *App) wizard() []screen { return a.screens[1:a.index("Manage")] }

func (a *App) Init() tea.Cmd {
	a.lastKey = time.Now() // the drift waits for a quiet spell from the start
	if deploy.HasAdminAPI(a.cfg) {
		go warmMaps()
	}
	ahead := a.prefetch(prefetched)
	if !plain && (!calm() && !motionOff() || a.waiting()) {
		a.bootAt = time.Now()
	}
	return tea.Batch(ahead, prefetchTick(), a.resume(), a.checkHealth(), checkOthers(), a.animate(), tea.RequestBackgroundColor, sendIcon(), hueTick(), whatsNew())
}

func (a *App) cur() screen { return a.screens[a.step] }

func (a *App) go_(dir int) tea.Cmd {
	return a.jump(a.step + dir)
}

func (a *App) jump(n int) tea.Cmd {
	if n < 0 || n >= len(a.screens) || n == a.step {
		return nil
	}
	if name := a.screens[n].name(); (name == "Mirrors" || name == "Host") && a.cur().name() != "Mirrors" && a.cur().name() != "Host" {
		a.mirrorsBack = a.step
	}
	if ds, ok := a.screens[n].(*deployScreen); ok {
		a.deployBack = a.step
		ds.fromManage = a.cur().name() == "Manage" || a.isTool(a.step)
	}
	a.cur().leave(a.cfg)
	if err := a.cfg.Save(); err != nil {
		a.status = "couldn't save config: " + err.Error()
	}
	if !a.retracing {
		a.trail = append(a.trail[max(0, len(a.trail)-49):], a.step)
	}
	if a.retracing {
		a.ahead = append(a.ahead, a.step)
	} else if !a.forwarding {
		a.ahead = nil // a new way taken
	}
	was := a.section()
	slog.Info("screen", "from", a.cur().name(), "to", a.screens[n].name())
	a.step = n
	a.noteTab()
	visited(a.cur().name())
	if sec := a.section(); sec != was {
		a.openSection(sec)
	}
	if g := a.groupHere(); a.groupShut[g] {
		a.toggleGroup(g)
	}
	a.sideWheeled = false
	// A repaint: a line the terminal drew wider than measured (some emoji)
	// would otherwise leave the last screen's rows behind.
	return tea.Batch(a.cur().enter(a.cfg), tea.ClearScreen)
}

// ownedMsg is a result for one screen, named by owner.
type ownedMsg interface{ owner() string }

func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(hueMsg); ok {
		return a, a.onHue()
	}
	if _, ok := msg.(tea.KeyPressMsg); ok {
		a.lastKey = time.Now()
	}
	// The terminal sends every move of the mouse; drawing a frame for each
	// one that only crosses blank space kept a core busy.
	if mm, ok := msg.(tea.MouseMotionMsg); ok && mm.Button == tea.MouseNone && !a.dragging && a.lastView.Content != "" {
		if a.hoverText(hits(mm)) == a.hover {
			a.sameView = true
			return a, nil
		}
	}
	if m, ok := msg.(restMsg); ok && m.id != a.resting {
		a.sameView = true // the cursor moved on: nothing to do or draw
		return a, nil
	}
	if _, ok := msg.(redrawMsg); ok {
		a.redrawSet = false
		return a, nil // its View draws what the keys before it did
	}
	if _, ok := msg.(animTickMsg); ok {
		animFrame++
		a.animOn = false
		var cmd tea.Cmd
		if f, ok := a.cur().(interface{ onFrame() tea.Cmd }); ok {
			cmd = f.onFrame()
		}
		return a, tea.Batch(cmd, a.animate())
	}
	k, isKey := msg.(tea.KeyPressMsg)
	a.noteHeading(msg)
	if isKey && k.String() == "." && a.idle() {
		return a, a.repeat()
	}
	idle, typing, n, on := a.idle(), a.cur().typing(), changes, a.cur().name()
	m, cmd := a.update(msg)
	if isKey && a.cur().name() == on {
		a.noteKey(k, idle, typing, changes != n)
	}
	a.logShown()
	return m, tea.Batch(cmd, a.animate(), a.runEnded(), a.wantRest(), a.drawLater(msg))
}

// frameGap is the least time between frames drawn for keys, the wheel and drags.
const frameGap = 16 * time.Millisecond

type redrawMsg struct{}

// drawLater skips the frame for a key or wheel turn that comes within
// frameGap of the last one drawn, and draws it once the gap's over: a
// held arrow repeats faster than a big list draws, and the keys queued
// behind the frames, the cursor running on after it was let go.
func (a *App) drawLater(msg tea.Msg) tea.Cmd {
	switch msg.(type) {
	case tea.KeyPressMsg, tea.MouseWheelMsg, tea.MouseMotionMsg: // motion that gets here drags
	default:
		return nil
	}
	since := time.Since(a.drawnAt)
	if since >= frameGap || a.lastView.Content == "" {
		return nil
	}
	a.sameView = true
	if a.redrawSet {
		return nil
	}
	a.redrawSet = true
	return tea.Tick(frameGap-since, func(time.Time) tea.Msg { return redrawMsg{} })
}

func (a *App) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	a.logMsg(msg)
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		a.w, a.h = m.Width, m.Height
	case tea.MouseMsg:
		return a.mouse(m)
	case tea.FocusMsg:
		a.away = false
		return a, a.animate() // it stopped while away
	case tea.BlurMsg:
		a.away = true
		return a, nil
	case refreshTickMsg:
		return a, a.onRefreshTick()
	case tea.BackgroundColorMsg:
		darkBackground = m.IsDark() // the theme's colours pick their shade as they're drawn
		termBG = m.Color            // Welcome's photo fades into it
		return a, nil
	case tea.PasteMsg:
		// Pasted text goes where text is typed, never to keys: a pasted
		// "x" mustn't delete anything.
		// One character at a time: as one message, a pasted "delete" or
		// "enter" would read as that key.
		if !(a.gotoOpen || a.cur().typing()) {
			return a, a.pasted(m.Content)
		}
		var cmds []tea.Cmd
		for _, r := range m.Content {
			if !(a.gotoOpen || a.cur().typing()) {
				break
			}
			_, cmd := a.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
			cmds = append(cmds, cmd)
		}
		return a, tea.Batch(cmds...)
	case ownedMsg:
		if r, ok := m.(opResult); ok {
			a.endChange(r)
			a.offerUndo(r)
		}
		// A screen's result reaches it even when another one is showing by
		// now, or the screen would wait for it forever; the menu dots it.
		var next tea.Cmd
		switch m.(type) {
		case tickMsg, dashTickMsg, hostTickMsg, liveTickMsg, replayTickMsg, flashOffMsg, // ticking, or streaming:
			logsFollowMsg, deployEventMsg, hostEventMsg, liveMsg, replayMsg: // nothing ended
		default:
			if a.background[m.owner()] {
				next = a.fetched(m.owner()) // loaded ahead: no dot, nobody left it
			} else if m.owner() != a.cur().name() {
				arrived[m.owner()] = true
			}
		}
		for _, s := range a.screens {
			if s.name() == m.owner() {
				return a, tea.Batch(s.update(msg), next)
			}
		}
		return a, tea.Batch(a.cur().update(msg), next)
	case editedMsg:
		a.edited(m)
		return a, nil
	case prefetchTickMsg:
		return a, tea.Batch(a.prefetch(prefetched), prefetchTick())
	case whatsNewMsg:
		a.news = m.rel
	case navMsg:
		return a, a.go_(int(m))
	case spaceRoomsMsg:
		cmd := a.jump(a.index("Rooms"))
		if rs, ok := a.cur().(*roomsScreen); ok && !rs.spaces {
			rs.within, rs.inSpace = append([]string{}, m.space.Children...), m.space.Title()
			rs.search.SetValue("")
			rs.cursor, rs.shape = 0, 0
			rs.sortRooms("")
		}
		return a, cmd
	case formDoneMsg:
		if _, ok := a.cur().(*manageScreen); ok {
			return a, a.cur().update(m)
		}
		if _, ok := a.cur().(toolScreen); ok {
			return a, a.cur().update(m)
		}
		if ps, ok := a.cur().(presetSaving); ok && ps.savingPreset() {
			return a, a.cur().update(m)
		}
		return a, a.go_(1)
	case switchServerMsg:
		return a, tea.Batch(a.switchServer(m), a.restartHealth())
	case heldMsg:
		return a, onHeld(m)
	case serverHealthMsg:
		if a.serverHealth == nil {
			a.serverHealth = map[string]*deploy.Health{}
		}
		a.serverHealth[m.name] = &m.h
		return a, nil
	case cheerMsg:
		a.status = string(m)
		return a, nil
	case undoBarMsg:
		if m.token != "" && a.cfg.AdminToken != m.token {
			a.cfg.AdminToken = m.token
			_ = a.cfg.Save()
		}
		a.status = sGood.Render(m.info)
		if m.err != nil {
			a.status = sBad.Render("✗ " + m.err.Error())
		}
		return a, nil
	case healthMsg, healthTickMsg:
		return a, a.onHealth(m)
	case gotoMsg:
		return a, a.jump(a.index(string(m)))
	case restMsg, picMsg:
		return a, a.onPicture(m)
	case showMsg:
		return a, a.show(m)
	case maintainMsg:
		a.screens[a.index("Maintenance")].(*maintenanceScreen).open(string(m))
		return a, a.jump(a.index("Maintenance"))
	case noteMsg:
		slog.Info(strings.TrimPrefix(string(m), "✓ "), "from", a.cur().name())
		a.status = sGood.Render(string(m))
		return a, nil
	case failNoteMsg:
		slog.Warn(strings.TrimPrefix(string(m), "✗ "), "from", a.cur().name())
		a.status = sBad.Render(string(m))
		return a, nil
	case autoBackMsg:
		if _, ok := a.cur().(*deployScreen); ok {
			a.status = sGood.Render("✓ " + m.text)
			return a, a.back()
		}
		return a, nil
	case runActionMsg:
		cmd := a.jump(a.index("Deploy"))
		if a.deployer().running {
			a.status = sWarn.Render("! one run at a time: this one is still going")
			return a, cmd
		}
		return a, tea.Batch(cmd, func() tea.Msg { return startDeployMsg{m.opts} })
	case tea.KeyPressMsg:
		if !a.cur().typing() && !a.gotoOpen && !remapped {
			if r := remap(m); r.String() != m.String() {
				remapped = true // once: a swap mustn't swap back
				defer func() { remapped = false }()
				return a.Update(r)
			}
		}
		a.bootAt, a.hover = time.Time{}, "" // a key: straight in
		a.noteRecipe(m)
		a.status = ""
		if !a.cur().typing() && !a.gotoOpen {
			keyUsed(a.cur().name(), m.String())
		}
		if m.String() == "ctrl+z" && a.callOff() {
			return a, nil
		}
		if a.undo.what != "" && !a.cur().typing() && !a.gotoOpen {
			if cmd := a.undoKey(m.String()); cmd != nil {
				return a, cmd
			}
		}
		if a.gotoOpen {
			return a.gotoKey(m)
		}
		if a.pop.open {
			return a.popupKey(m)
		}
		if a.colsOpen {
			return a.colsKey(m)
		}
		if ok, cmd := a.markKey(m.String()); ok {
			return a, cmd
		}
		if a.views.open {
			return a.viewsKey(m)
		}
		if a.saidOpen || a.news != nil {
			a.saidOpen, a.news = false, nil // any key closes them
			return a, nil
		}
		if m.String() == "alt+m" {
			a.saidOpen = true
			return a, nil
		}
		if _, ok := a.cur().(viewable); ok && m.String() == "V" && !a.cur().typing() {
			a.openViews()
			return a, nil
		}
		if e, ok := a.cur().(exportable); ok && m.String() == "E" && !a.cur().typing() {
			return a, a.exportList(e)
		}
		if _, ok := a.cur().(colScreen); ok && m.String() == "C" && !a.cur().typing() {
			a.colsOpen, a.colsCur = true, 0
			return a, nil
		}
		if m.String() == "ctrl+g" && !(a.cur().name() == "Deploy" && a.cur().(*deployScreen).running) {
			a.gotoOpen = false
			return a, a.toggleMode()
		}
		if m.String() == "ctrl+e" && !a.cur().typing() && a.drawer(80) != "" {
			if ds := a.deployer(); ds.shown || !ds.running && !ds.unseen { // the drawer is a change elsewhere
				screen, _ := a.elsewhere()
				return a, a.jump(a.index(screen))
			}
			return a, a.jump(a.index("Deploy"))
		}
		if m.String() == "alt+a" && !a.cur().typing() {
			return a, a.toggleRefresh()
		}
		if m.String() == "alt+z" && !a.cur().typing() {
			here := a.cur().name() == "Audit"
			cmd := a.jump(a.index("Audit"))
			if s, ok := a.cur().(*auditScreen); ok {
				s.session = !here || !s.session // from elsewhere: on; on the log: on and off
				s.refilter()
			}
			return a, cmd
		}
		if m.String() == "alt+p" && !a.cur().typing() {
			sharing = !sharing
			a.status = sMuted.Render("screen-share: off")
			if sharing {
				a.status = sMuted.Render("screen-share: names in IDs and emails, IP addresses and tokens hidden; alt+p shows them")
			}
			return a, nil
		}
		if m.String() == "alt+r" && !a.cur().typing() {
			deploy.ReadOnly = !deploy.ReadOnly
			a.status = sMuted.Render("read-only: off, changes are made again")
			if deploy.ReadOnly {
				a.status = sWarn.Render("read-only: on") + sMuted.Render(", nothing on the server is changed; alt+r allows it again")
			}
			return a, nil
		}
		if m.String() == "ctrl+f" && !a.cur().typing() { // typing, it moves the cursor on
			a.timing.on = !a.timing.on
			a.status = sMuted.Render("frame times: " + map[bool]string{true: "on, in the header (ctrl+f hides them)", false: "off"}[a.timing.on])
			return a, nil
		}
		if m.String() == "ctrl+a" && !a.cur().typing() {
			a.status = sMuted.Render(toggleCalm())
			return a, a.animate()
		}
		if m.String() == "|" && !a.cur().typing() {
			a.split = !a.split
			a.status = sMuted.Render("split: off")
			if other := a.splitOther(); a.split && other != nil {
				a.status = sMuted.Render("split: ") + sTitle.Render(other.name()) + sMuted.Render(" beside, to look at; | closes it")
			}
			return a, nil
		}
		if m.String() == "ctrl+k" {
			a.openGoto()
			return a, nil
		}
		if m.String() == "alt+s" {
			return a, a.openSwitcher()
		}
		if cmd, ok := a.tabKey(m.String()); ok && !a.sheetOpen {
			return a, cmd
		}
		if m.String() == "alt+left" && !a.sheetOpen && !a.inMenu() && !a.deployer().running {
			return a, a.retrace()
		}
		if m.String() == "alt+right" && !a.sheetOpen && !a.inMenu() && !a.deployer().running {
			return a, a.forward()
		}
		if m.String() == "alt+c" {
			return a, a.copyScreen()
		}
		if m.String() == "y" && !a.sheetOpen && !a.inMenu() {
			if cmd, ok := a.copyID(); ok {
				return a, cmd
			}
		}
		if m.String() == "Y" && !a.sheetOpen && !a.inMenu() {
			if cmd, ok := a.copyAs(); ok {
				return a, cmd
			}
		}
		closing := a.sheetOpen
		if a.sheetOpen {
			a.sheetOpen, a.sheetWhy = false, ""
			if m.String() == "esc" || m.String() == "q" {
				return a, nil
			}
		}
		if a.inMenu() {
			return a.menuKey(m)
		}
		switch m.String() {
		case "?":
			if !a.cur().typing() {
				a.sheetOpen, a.sheetWhy = true, ""
				return a, nil
			}
		case "ctrl+c":
			if d := a.deployer(); d.running { // stop the run, never leave it behind
				d.abort()
				return a, a.jump(a.index("Deploy"))
			}
			a.cur().leave(a.cfg)
			_ = a.cfg.Save()
			return a, tea.Quit
		case "esc":
			if mapFull == a.cur().name() {
				mapFull = ""
				return a, nil
			}
			if cs, ok := a.cur().(*componentsScreen); ok && (cs.filtering || cs.filter.Value() != "") {
				break
			}
			if ms, ok := a.cur().(*manageScreen); ok && ms.inSubview() {
				break
			}
			if eh, ok := a.cur().(escHandler); ok && eh.handlesEsc() {
				break
			}
			return a, a.back()
		case "ctrl+n", "pgdown":
			if a.step >= 1 && a.step < a.index("Review") {
				if p, ok := a.cur().(pager); ok {
					if cmd, moved := p.nextPage(); moved {
						return a, cmd
					}
				}
				return a, a.go_(1)
			}
		case "ctrl+p", "pgup":
			// Past the wizard, pgup scrolls the screen (the deploy log,
			// Fine-tune's lists), as pgdown does; ctrl+p still goes back.
			if m.String() == "pgup" && a.step > a.index("Review") {
				break
			}
			return a, a.back()
		case "ctrl+b":
			if a.compact() {
				a.menuOpen, a.menuTop, a.menuKeys, a.menuFollow = true, 0, true, true
				a.selectHere()
			} else {
				a.focusSidebar()
			}
			return a, nil
		case "ctrl+l":
			a.cycleLayout()
			a.status = sMuted.Render("layout: ") + sTitle.Render(a.layoutName())
			return a, nil
		case "ctrl+q":
			a.status = sMuted.Render(toggleBell())
			return a, nil
		case "ctrl+y":
			cycleTheme()
			a.status = sMuted.Render("theme: ") + sTitle.Render(themeName)
			return a, nil
		case "ctrl+s":
			a.cur().leave(a.cfg)
			if err := a.cfg.Save(); err != nil {
				a.status = sBad.Render("save failed: " + err.Error())
			} else {
				a.status = sGood.Render("✓ answers saved to " + tildePath(config.Dir()))
			}
			return a, nil
		case "q":
			if !a.cur().typing() && !a.deployer().running && !slices.ContainsFunc(a.cur().keys(), func(k [2]string) bool { return k[0] == "q" && k[1] != "quit" }) { // Media's q quarantines
				a.cur().leave(a.cfg)
				_ = a.cfg.Save()
				return a, tea.Quit
			}
		}
		// A letter that does nothing here shows the keys that do something.
		if len(m.String()) == 1 && !a.cur().typing() && !closing {
			before := a.frame()
			cmd := a.cur().update(msg)
			if cmd == nil && a.frame() == before {
				a.sheetOpen, a.sheetWhy = true, m.String()
			}
			return a, cmd
		}
	}
	return a, a.cur().update(msg)
}

// back leaves the current screen: Deploy returns to where it was started
// from and Manage to Welcome.
func (a *App) back() tea.Cmd {
	if a.simple {
		switch _, tool := a.cur().(toolScreen); {
		case a.cur().name() == "Home":
			return nil
		case tool, a.step == 0, a.cur().name() == "Manage":
			return a.jump(a.index("Home"))
		}
	}
	switch a.cur().name() {
	case "Deploy":
		return a.jump(a.deployBack)
	case "Mirrors", "Host":
		return a.jump(a.mirrorsBack)
	case "Manage":
		return a.jump(0)
	}
	if _, ok := a.cur().(toolScreen); ok {
		return a.jump(a.index("Manage"))
	}
	return a.go_(-1)
}

// View is the frame, full screen, with the mouse unless it's turned off.
func (a *App) View() tea.View {
	if a.sameView {
		a.sameView = false
		return a.lastView
	}
	start := time.Now()
	v := tea.NewView(a.frame())
	a.noteFrame(time.Since(start))
	v.AltScreen = true
	v.ReportFocus = true
	if a.cfg != nil {
		v.WindowTitle = a.windowTitle()
	}
	if mouseOn {
		v.MouseMode = tea.MouseModeAllMotion // hover help (hover.go) needs moves without a button
	}
	a.lastView, a.drawnAt = v, time.Now()
	return v
}

// mouseOn is off with --no-mouse.
var mouseOn = true

// SetNoMouse leaves the mouse to the terminal, for selecting text.
func SetNoMouse() { mouseOn = false }

func (a *App) frame() (out string) {
	frameNo++
	drawing = frameNo
	defer func() { drawing = 0 }()
	defer func() { out = share(visualRTL(out)) }()
	if plain {
		defer func() { out = plainText.Replace(ansi.Strip(out)) }()
	}
	if a.w == 0 {
		return ""
	}
	if a.booting() {
		return a.bootView()
	}
	noteSaid(a.status)
	lastBar = scrollbar{} // until a list on this frame draws one
	marked = marked[:0]
	colPrefs = nil                // read again: a server's switch or C may have changed them
	if a.compact() && !a.simple { // Simple has no menu to fold away
		return a.compactView()
	}
	if mapFull != "" { // f: the map alone, the whole terminal
		if mapFull == a.cur().name() {
			return a.cur().view(a.w, a.h)
		}
		mapFull = ""
	}
	a.menuOpen = false // the compact layout's; ? opens the sheet here too
	header := a.header(a.w)
	if a.compact() { // only Simple gets here narrow
		header = a.compactHeader(a.w)
	}
	footer := a.footer(a.w)
	// With the menu open, it shows the steps; the stepper line is only
	// needed beside the folded rail.
	sideW := a.sidebarWidth()
	if a.simple {
		sideW = 0
	}
	w := a.w - sideW
	stepper := ""
	if a.sidebarRail() && !a.simple {
		stepper = a.stepper(w)
	}

	// The body panel's border takes 2 rows; its padding takes padY rows on
	// each side, and the title plus a blank line take two more.
	stepH := 0
	if stepper != "" {
		stepH = lipgloss.Height(stepper)
	}
	bodyH := a.h - lipgloss.Height(header) - stepH - lipgloss.Height(footer) - 2
	padY, padX := 1, 3
	if bodyH < 24 {
		padY = 0
	}
	if w < 80 {
		padX = 1
	}
	inner := w - 2 - 2*padX
	title := sTitle.Render(a.cur().title())
	if a.cur().name() == "Home" {
		title = a.healthSentence()
	}
	if t := tipFor(a.cur().name()); t != "" && !a.simple && lipgloss.Width(title)+len(" ✦ ")+lipgloss.Width(t) <= inner {
		title += sFaint.Render("   ✦ " + t)
	}
	contentH := max(3, bodyH-2*padY-2)
	if tabs := a.tabStrip(inner); tabs != "" && !a.gotoOpen && !a.sheetOpen {
		title, contentH = tabs+"\n\n"+title, max(3, contentH-2)
	}
	var content string
	if a.gotoOpen {
		title, content = sTitle.Render(a.gotoTitle())+sMuted.Render("  enter goes · esc closes"), a.gotoView(inner, contentH)
	} else if a.sheetOpen {
		title, content = sTitle.Render("Keys")+sMuted.Render("  any key closes this"), a.sheetView(inner, contentH)
		if a.sheetWhy != "" {
			title = sKey.Render(a.sheetWhy) + sMuted.Render(" does nothing here; these do  ·  any key closes this")
		}
	} else {
		content = a.screenView(inner, contentH)
	}
	if lipgloss.Width(content) > inner {
		content = lipgloss.NewStyle().Width(inner).Render(content) // wrapped here, so it's counted as shown
	}
	drawer := ""
	if !a.gotoOpen && !a.sheetOpen {
		drawer = a.drawer(inner)
	}
	if drawer != "" {
		contentH = max(3, contentH-lipgloss.Height(drawer)-1)
	}
	if lines := strings.Split(content, "\n"); len(lines) > contentH {
		content = strings.Join(lines[:contentH], "\n") // never push the header off screen
	}
	if drawer != "" { // at the panel's foot
		content += strings.Repeat("\n", contentH-lipgloss.Height(content)+1) + drawer
	}
	panel := sPanel.BorderStyle(lipgloss.HiddenBorder()) // space, not a box: the sidebar's rule parts them
	body := panel.Padding(padY, padX).Width(w).Height(max(3, bodyH) + 2).Render(title + "\n\n" + content)
	if !a.simple {
		body = lipgloss.JoinHorizontal(lipgloss.Top, a.sidebar(max(3, bodyH)), body)
	}

	parts := []string{header}
	if stepper != "" {
		parts = append(parts, stepper)
	}
	return a.scan(lipgloss.JoinVertical(lipgloss.Left, append(parts, body, footer)...))
}

func (a *App) header(w int) string {
	tag := sMuted.Render("  matrix, deployed anywhere")
	if s := feast(seasonDay()); s != "" {
		tag = "  " + s
	}
	brand := brandMark() + " " + brandName() + tag
	mode := hoverTip("ONLINE", badge("ONLINE", cMint))
	if a.cfg.Sources.Blackout {
		mode = hoverTip("BLACKOUT-READY", badge("BLACKOUT-READY", cAmber))
	} else if a.cfg.Sources.IPFS {
		mode = hoverTip("IPFS", badge("IPFS", cPurple))
	}
	if deploy.ReadOnly {
		mode = hoverTip("READ-ONLY", badge("READ-ONLY", cRed)) + " " + mode
	}
	if sharing {
		mode = hoverTip("SHARING", badge("SHARING", cPink)) + " " + mode
	}
	if hb := a.healthBadge(false); hb != "" {
		mode = hoverTip("health", hb) + "   " + mode
	}
	if od := a.otherDots(); od != "" {
		mode = mark("tip:others", od) + "  " + mode // a click: alt+s
	}
	if a.timing.on {
		mode = sFaint.Render(fmt.Sprintf("%.1fms · %d/s", a.timing.avg.Seconds()*1000, a.timing.fps)) + "  " + mode
	}
	if sky := a.weather(time.Now()); sky != "" {
		mode = hoverTip("weather", sky) + "  " + mode
	}
	if v := vitalSigns(time.Now()); v != "" && lipgloss.Width(brand+v+mode)+6 <= w { // only where it fits
		mode = hoverTip("vitals", v) + "   " + mode
	}
	gap := w - lipgloss.Width(brand) - lipgloss.Width(mode) - 2
	return " " + brand + strings.Repeat(" ", max(1, gap)) + mode
}

func (a *App) stepper(w int) string {
	server := ""
	if p := config.Active(); p != config.DefaultProfile {
		server = sFaint.Render("  ·  server " + p)
	}
	domain := a.cfg.Domain
	if domain == "" {
		domain = "(no domain yet)"
	}
	if a.cur().name() == "Mirrors" {
		return " " + sAccent.Render("⇅ Mirrors") + sMuted.Render("  what deploys download") + server
	}
	if a.cur().name() == "Host" {
		return " " + sAccent.Render("⇄ Host") + sMuted.Render("  share interzone's files over IPFS")
	}
	if _, ok := a.cur().(toolScreen); ok {
		return " " + sAccent.Render("◆ Manage") + sMuted.Render("  "+domain) + sFaint.Render("  ›  ") + sTitle.Render(a.cur().name()) + server
	}
	_, fromTool := a.screens[a.deployBack].(toolScreen)
	if a.cur().name() == "Manage" || (a.cur().name() == "Deploy" && (a.deployBack == a.index("Manage") || fromTool)) {
		return " " + sAccent.Render("◆ Manage") + sMuted.Render("  "+domain) + server
	}
	var parts, dots []string
	for i, s := range a.wizard() {
		idx := i + 1
		switch {
		case idx == a.step:
			parts = append(parts, sAccent.Render("◉ "+s.name()))
			dots = append(dots, sAccent.Render("◉"))
		case idx < a.step:
			parts = append(parts, sGood.Render("●")+sMuted.Render(" "+s.name()))
			dots = append(dots, sGood.Render("●"))
		default:
			parts = append(parts, sFaint.Render("○ "+s.name()))
			dots = append(dots, sFaint.Render("○"))
		}
	}
	line := " " + strings.Join(parts, sFaint.Render("  ─  "))
	if lipgloss.Width(line) > w {
		// Too narrow: show dots plus the current step's name.
		line = " " + strings.Join(dots, "  ")
		if a.step > 0 {
			line += "  " + sAccent.Render(a.cur().name())
		}
	}
	return line
}

// layoutAware screens lay themselves out differently in the compact layout.
type layoutAware interface{ setCompact(bool) }

func (a *App) screenView(w, h int) string {
	if la, ok := a.cur().(layoutAware); ok {
		la.setCompact(a.compact())
	}
	if _, ok := a.cur().(colScreen); ok && a.colsOpen {
		return a.colsView(w, h)
	}
	if _, ok := a.cur().(viewable); ok && a.views.open {
		return a.viewsView(w, h)
	}
	if a.saidOpen {
		return a.saidView(w, h)
	}
	if a.news != nil {
		return a.whatsNewView(w, h)
	}
	a.colsOpen, a.views.open = false, false // left the screen they were for
	if other := a.splitOther(); a.split && other != nil && w >= 140 {
		lw := (w - 3) / 2
		left := strings.Split(a.cur().view(lw, h), "\n")
		right := strings.Split(zoneMarks.ReplaceAllString(other.view(w-lw-3, h), ""), "\n") // to look at: its clicks would go to the left one
		out := make([]string, max(len(left), len(right)))
		for i := range out {
			l, r := "", ""
			if i < len(left) {
				l = left[i]
			}
			if i < len(right) {
				r = right[i]
			}
			out[i] = l + strings.Repeat(" ", max(0, lw-lipgloss.Width(l))) + sFaint.Render(" │ ") + r
		}
		return strings.Join(out, "\n")
	}
	return a.cur().view(w, h)
}

// zoneMarks are bubblezone's marks in a string.
var zoneMarks = regexp.MustCompile("\x1b\\[\\d+z")

// splitOther is the screen | shows beside this one: the last other screen
// come from, not Deploy; nil if there's none.
func (a *App) splitOther() screen {
	for i := len(a.trail) - 1; i >= 0; i-- {
		if s := a.screens[a.trail[i]]; s.name() != a.cur().name() && s.name() != "Deploy" && a.trail[i] != 0 {
			return s
		}
	}
	return nil
}

// escListed reports whether the screen's own keys say what esc does.
func (a *App) escListed() bool {
	for _, k := range a.cur().keys() {
		if k[0] == "esc" {
			return true
		}
	}
	return false
}

func (a *App) footer(w int) string {
	keys := slices.Clone(a.cur().keys())
	if _, ok := a.cur().(colScreen); ok && !a.cur().typing() {
		keys = append(keys, [2]string{"C", "columns"})
	}
	if a.saidOpen || a.news != nil {
		keys = [][2]string{{"esc", "close"}}
	} else if a.views.open {
		keys = [][2]string{{"↑↓", "choose"}, {"enter", "use or save"}, {"x", "forget"}, {"esc", "close"}}
	} else if a.colsOpen {
		keys = [][2]string{{"↑↓", "choose"}, {"space", "show or hide"}, {"esc", "close"}}
	} else if a.sideFocus {
		keys = a.menuKeyHints()
	} else if a.step > 0 && !a.escListed() && a.cur().name() != "Home" {
		keys = append(keys, [2]string{"esc", "back"})
	}
	if !a.cur().typing() {
		keys = append(keys, [2]string{"?", "all keys"}) // ? types itself in a form
	}
	if k, ok := a.refreshHint(); ok {
		keys = append([][2]string{k}, keys...)
	}
	keys = append(keys, [2]string{"ctrl+c", "quit"})
	return a.footerMemo.draw(fmt.Sprint(keys, w, a.statusText()), func() string {
		join := func(sep string) string {
			var parts []string
			for _, k := range keys {
				parts = append(parts, hint(k[0], k[1]))
			}
			return " " + strings.Join(parts, sFaint.Render(sep))
		}
		line := join("   ·   ")
		if lipgloss.Width(line) > w {
			line = join(" · ")
		}
		// Still too wide: leave out the hints everyone knows, quit and then
		// the arrows, before the screen's own keys get cut off.
		for _, drop := range []string{"ctrl+c", "↑↓"} {
			if lipgloss.Width(line) <= w {
				break
			}
			keys = slices.DeleteFunc(keys, func(k [2]string) bool { return k[0] == drop })
			line = join(" · ")
		}
		// Still: the screen's last keys give way, before "? all keys".
		for lipgloss.Width(line) > w && len(keys) > 2 && keys[len(keys)-1][0] == "?" {
			keys = slices.Delete(keys, len(keys)-2, len(keys)-1)
			line = join(" · ")
		}
		if st := a.statusText(); st != "" {
			line = " " + st
		}
		return truncateANSI(line, w)
	})
}

// hint is a footer key hint; a one-key hint is clickable as a whole.
func hint(key, desc string) string {
	if _, ok := keyMsg(key); ok {
		return mark("key:"+key, sKey.Render(shownKey(key))+" "+sMuted.Render(desc))
	}
	return keyLink(key) + " " + sMuted.Render(desc)
}

func truncateANSI(s string, w int) string {
	if lipgloss.Width(s) <= w {
		return s
	}
	return lipgloss.NewStyle().MaxWidth(w).Render(s)
}

// switchServerMsg makes another saved server the active one. With fresh
// set, it is a new server and the wizard starts.
type switchServerMsg struct {
	name  string
	cfg   *config.Config
	fresh bool
	note  string // the status line afterwards, if not the usual
}

func (a *App) switchServer(m switchServerMsg) tea.Cmd {
	a.cur().leave(a.cfg)
	if err := a.cfg.Save(); err != nil {
		a.status = sBad.Render("couldn't save config: " + err.Error())
		return nil
	}
	from := config.Active()
	a.SavePlace()            // before the switch: it's kept under the server being left
	held, planned = nil, nil // they were for the server being left
	if err := config.SetActive(m.name); err != nil {
		a.status = sBad.Render("couldn't switch: " + err.Error())
		return nil
	}
	*a.cfg = *m.cfg                                // every screen holds this pointer
	back := a.noteServerPlace(from, m.name, a.cfg) // and the tabs become this server's
	a.trail = nil
	deploy.Backfill(a.cfg)
	if err := a.cfg.Save(); err != nil {
		a.status = sBad.Render("couldn't save config: " + err.Error())
	}
	a.status = sGood.Render("✓ now working on " + m.name)
	if m.note != "" {
		a.status = sGood.Render(m.note)
	}
	target := 0
	switch {
	case m.fresh:
		target = a.index("Server")
	case back != "":
		target = a.index(back)
	case a.cfg.Installed() || a.cfg.APIOnly:
		target = a.index("Manage")
	}
	a.step = target
	cmd := a.cur().enter(a.cfg)
	if p, _, ok := loadCache[place]("place"); ok && back != "" { // now the server switched to's
		a.usePlace(p)
	}
	return cmd
}

// drawing is the frame being drawn, 0 between frames: what's worked out
// for a frame can be kept until it's drawn, and no longer.
var drawing, frameNo int
