package ui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// A column dropped from the middle (the sorted one kept, or a flexible
// one in the middle) leaves each cell under its own header.
func TestColumnsKeepCells(t *testing.T) {
	demoApp(t, 80, 24) // sets up the click zones tableView marks
	cols := fitCols(40, "media", col{title: "name"}, col{title: "seen", w: 9}, col{title: "joined", w: 10}, col{title: "media", w: 8, right: true})
	var titles []string
	for _, c := range cols {
		titles = append(titles, c.title)
	}
	if got := strings.Join(titles, ","); got != "name,seen,media" {
		t.Fatalf("kept %s", got)
	}
	row := ansi.Strip(cells(cols, "alice", "2h ago", "2026-01-01", "380 MB"))
	if strings.Contains(row, "2026") || !strings.Contains(row, "380 MB") {
		t.Errorf("row %q", row)
	}
	head := ansi.Strip(colHeader(cols, "media"))
	if strings.Contains(head, "joined") || !strings.Contains(head, "media") {
		t.Errorf("header %q", head)
	}
	tv := ansi.Strip(tableView(cols, "media", 1, func(int) []string { return []string{"alice", "2h ago", "2026-01-01", "380 MB"} }, 0, 5, 42, func(int) string { return "row:0" }))
	for _, w := range []int{42, 47, 60} { // a list longer than it fits has a scrollbar, inside the width
		long := tableView(cols, "media", 50, func(int) []string { return []string{"alice", "2h ago", "2026-01-01", "380 MB"} }, 0, 8, w, func(int) string { return "row:0" })
		for i, l := range strings.Split(long, "\n") {
			if lipgloss.Width(l) > w {
				t.Errorf("%d wide: line %d is %d: %q", w, i, lipgloss.Width(l), ansi.Strip(l))
			}
		}
	}
	if strings.Contains(tv, "2026") || !strings.Contains(tv, "380 MB") {
		t.Errorf("table:\n%s", tv)
	}
	// The flexible column in the middle: the ones after it still line up.
	cols = fitCols(40, "", col{title: "when", w: 9}, col{title: "room", w: 22}, col{title: "reason"}, col{title: "sent by", w: 26})
	if row := ansi.Strip(cells(cols, "2h ago", "Lounge", "spam", "@x:y")); !strings.Contains(row, "spam") || strings.Contains(row, "Lounge") {
		t.Errorf("flex row %q", row)
	}
}
