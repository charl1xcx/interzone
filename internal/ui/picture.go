package ui

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	_ "golang.org/x/image/webp"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── Profile pictures ───────────────────────────────────────────────
//
// Users' and Rooms' cards show the picture of the person or room under
// the cursor, in terminals with kitty's graphics protocol and its Unicode
// placeholders (kitty, Ghostty): the image is sent once, then drawn by
// cells of a placeholder character the renderer moves like any text.
// Fetched once the cursor rests on a row, and kept for the run.

const picCols, picRows = 16, 8

// picturesOK is whether the terminal draws them; not through tmux, which
// passes them on only when told to.
var picturesOK = picturesBy(os.Getenv)

func picturesBy(env func(string) string) bool {
	if env("TMUX") != "" {
		return false
	}
	return env("KITTY_WINDOW_ID") != "" || env("TERM") == "xterm-kitty" ||
		env("TERM_PROGRAM") == "ghostty" || env("TERM") == "xterm-ghostty"
}

// pictured is a screen whose card can show a picture: the selected row's
// person or room, and the login to fetch it with.
type pictured interface {
	pictureOf() (id string, login deploy.AdminLogin)
}

type pic struct {
	num   int // the image's number in the terminal: its placeholders' colour
	ready bool
}

var pics struct {
	server  string
	of      map[string]*pic // by @person or !room; num 0: none
	byNum   [256]string
	next    int
	waiting string // fetched once the cursor rests here
}

type picRestMsg struct{ id string }
type picMsg struct {
	server, id string
	image      []byte
}

// wantPicture asks for the selected row's picture once the cursor rests.
func (a *App) wantPicture() tea.Cmd {
	s, ok := a.cur().(pictured)
	if !ok || !picturesOK {
		return nil
	}
	if pics.server != config.Active() {
		pics.server, pics.of = config.Active(), map[string]*pic{}
	}
	id, _ := s.pictureOf()
	if id == "" || pics.of[id] != nil || pics.waiting == id {
		return nil
	}
	pics.waiting = id
	return tea.Tick(400*time.Millisecond, func(time.Time) tea.Msg { return picRestMsg{id} })
}

func (a *App) onPicture(msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case picRestMsg:
		s, ok := a.cur().(pictured)
		if !ok || pics.waiting != m.id {
			return nil
		}
		pics.waiting = ""
		id, login := s.pictureOf()
		if id != m.id || pics.of[id] != nil {
			return nil
		}
		pics.of[id] = &pic{} // asked: not again
		c, srv := a.cfg.Clone(), config.Active()
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			img, _ := deploy.Avatar(ctx, c, &login, id) // none shown when it fails
			return picMsg{srv, id, img}
		}
	case picMsg:
		p := pics.of[m.id]
		if m.server != pics.server || p == nil {
			return nil
		}
		data := toPNG(m.image)
		if data == nil {
			return nil
		}
		// Numbers 16–255: a 256-colour foreground survives any colour
		// downsampling. Reusing one forgets the picture that had it.
		p.num = 16 + pics.next%240
		pics.next++
		if old := pics.byNum[p.num]; old != "" && old != m.id {
			delete(pics.of, old)
		}
		pics.byNum[p.num], p.ready = m.id, true
		return tea.Raw(kittyImage(p.num, data))
	}
	return nil
}

// toPNG is the picture as a PNG, nil when it isn't one Go reads or is
// too big to be a thumbnail.
func toPNG(b []byte) []byte {
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(b)); err != nil || cfg.Width > 2048 || cfg.Height > 2048 {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	var out bytes.Buffer
	if png.Encode(&out, img) != nil {
		return nil
	}
	return out.Bytes()
}

// kittyImage sends the PNG as image num, with a virtual placement of
// picCols×picRows cells its placeholders draw.
func kittyImage(num int, data []byte) string {
	enc := base64.StdEncoding.EncodeToString(data)
	var b strings.Builder
	for i := 0; i < len(enc); i += 4096 {
		chunk, more := enc[i:min(len(enc), i+4096)], 1
		if i+4096 >= len(enc) {
			more = 0
		}
		if i == 0 {
			fmt.Fprintf(&b, "\x1b_Ga=T,U=1,f=100,q=2,i=%d,c=%d,r=%d,m=%d;%s\x1b\\", num, picCols, picRows, more, chunk)
		} else {
			fmt.Fprintf(&b, "\x1b_Gm=%d;%s\x1b\\", more, chunk)
		}
	}
	return b.String()
}

// The first of kitty's row and column diacritics.
var picMarks = []rune{0x305, 0x30D, 0x30E, 0x310, 0x312, 0x33D, 0x33E, 0x33F,
	0x346, 0x34A, 0x34B, 0x34C, 0x350, 0x351, 0x352, 0x357}

// pictureRows are the placeholder lines drawing id's picture, nil when
// it isn't there (yet).
func pictureRows(id string) []string {
	p := pics.of[id]
	if !picturesOK || p == nil || !p.ready || pics.server != config.Active() {
		return nil
	}
	rows := make([]string, picRows)
	for r := range rows {
		var b strings.Builder
		fmt.Fprintf(&b, "\x1b[38;5;%dm", p.num)
		for c := range picCols {
			b.WriteRune(0x10EEEE)
			b.WriteRune(picMarks[r])
			b.WriteRune(picMarks[c])
		}
		b.WriteString("\x1b[39m")
		rows[r] = b.String()
	}
	return rows
}

// withPicture puts id's picture at the right of a card's first lines,
// the details running down beside it.
func withPicture(lines []string, id string, inner int) []string {
	rows := pictureRows(id)
	if rows == nil || inner < 52 {
		return lines
	}
	for len(lines) < picRows {
		lines = append(lines, "")
	}
	room := inner - picCols - 1
	for i, r := range rows {
		l := truncateANSI(lines[i], room)
		lines[i] = l + strings.Repeat(" ", room-lipgloss.Width(l)+1) + r
	}
	return lines
}
