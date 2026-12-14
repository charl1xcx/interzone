package ui

import (
	"math"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The tiles fill the space without overlapping, each as big as its share.
func TestSquarify(t *testing.T) {
	areas := []float64{30, 20, 15, 10, 10, 8, 4, 2, 1}
	rs := squarify(areas, tmRect{0, 0, 10, 10})
	if len(rs) != len(areas) {
		t.Fatalf("%d tiles for %d areas", len(rs), len(areas))
	}
	var sum float64
	for i, r := range rs {
		if math.Abs(r.w*r.h-areas[i]) > 1e-6 {
			t.Errorf("tile %d: %.2f, wants %.2f", i, r.w*r.h, areas[i])
		}
		if r.x < -1e-9 || r.y < -1e-9 || r.x+r.w > 10+1e-9 || r.y+r.h > 10+1e-9 {
			t.Errorf("tile %d out of the space: %+v", i, r)
		}
		for j := range i {
			o := rs[j]
			if r.x+1e-9 < o.x+o.w && o.x+1e-9 < r.x+r.w && r.y+1e-9 < o.y+o.h && o.y+1e-9 < r.y+r.h {
				t.Errorf("tiles %d and %d overlap", i, j)
			}
		}
		sum += r.w * r.h
	}
	if math.Abs(sum-100) > 1e-6 {
		t.Errorf("they cover %.2f of 100", sum)
	}
}

// Media's uploaders as tiles beside the list: the biggest named, the
// tail put together, a tile's click selecting its row.
func TestMediaTreemap(t *testing.T) {
	demoApp(t, 100, 30)
	var items []tmItem
	for i, b := range []int64{900, 400, 200, 100, 50, 25, 12, 6, 3, 2, 1, 1, 1, 1, 1, 1, 1} {
		items = append(items, tmItem{name: string(rune('a' + i)), bytes: b << 20, row: i})
	}
	marked = marked[:0]
	lines := treemap(items, 50, 16, 1)
	if len(lines) != 16 {
		t.Fatalf("%d lines", len(lines))
	}
	got := ansi.Strip(strings.Join(lines, "\n"))
	for _, want := range []string{"900 MB", "400 MB"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	ids := strings.Join(marked, " ")
	if !strings.Contains(ids, "row:0#") || !strings.Contains(ids, "row:1#") || strings.Contains(ids, "row:16#") {
		t.Errorf("the tiles click as %s", ids) // the last ones are in the rest's tile, which doesn't
	}
}
