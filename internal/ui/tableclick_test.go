package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	zone "github.com/lrstanley/bubblezone/v2"

	"interzone/internal/deploy"
)

// A column's title sorts by it when clicked, and a click on a row picks
// it where it is, without scrolling the table.
func TestTableClicks(t *testing.T) {
	a := demoApp(t, 120, 24)
	openRooms(a)
	rs := a.cur().(*roomsScreen)
	for i := range 40 {
		rs.all = append(rs.all, deploy.Room{ID: fmt.Sprintf("!r%02d:example.org", i), Name: fmt.Sprintf("room %02d", 39-i), Members: i})
	}
	rs.sortRooms("")
	at := func(prefix string) (int, int, bool) {
		a.frame()
		for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			for _, id := range marked { // bubblezone records zones in the background
				if strings.HasPrefix(id, prefix) {
					if z := zone.Get(id); !z.IsZero() {
						return z.StartX, z.StartY, true
					}
				}
			}
		}
		return 0, 0, false
	}
	click := func(x, y int) { a.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: x, Y: y}) }

	x, y, ok := at("col:name#")
	if !ok {
		t.Fatal("the name column's title isn't clickable")
	}
	click(x, y)
	if roomSorts[rs.sortBy] != "name" || rs.list[0].Name != "Book club" {
		t.Fatalf("sorted by %s, first %q", roomSorts[rs.sortBy], rs.list[0].Name)
	}

	// The lowest row in view keeps its place when clicked.
	low, ly := -1, 0
	a.frame()
	time.Sleep(50 * time.Millisecond)
	for i := range rs.list {
		if _, y, ok := at(fmt.Sprintf("row:%d#", i)); ok && y > ly {
			low, ly = i, y
		} else if low >= 0 {
			break
		}
	}
	if low < 5 {
		t.Fatalf("lowest row in view: %d", low)
	}
	x, _, _ = at(fmt.Sprintf("row:%d#", low))
	click(x, ly)
	if rs.cursor != low {
		t.Fatalf("cursor %d after clicking row %d", rs.cursor, low)
	}
	if _, y, _ := at(fmt.Sprintf("row:%d#", low)); y != ly {
		t.Errorf("the clicked row moved from line %d to %d", ly, y)
	}
}
