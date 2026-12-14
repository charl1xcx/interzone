package ui

import (
	"cmp"
	"math"
	"slices"
	"time"
)

// ── ctrl+k remembers ───────────────────────────────────────────────
//
// What's gone to through ctrl+k is counted, per server; with nothing typed,
// the box opens on the most used of late, so the usual trip is ctrl+k enter.

type visit struct {
	N  int
	At time.Time
}

const recentShown = 6

// noteVisit counts a trip to the entry labelled label.
func noteVisit(label string) {
	vs, _, _ := loadCache[map[string]visit]("goto-recent")
	if vs == nil {
		vs = map[string]visit{}
	}
	vs[label] = visit{vs[label].N + 1, time.Now()}
	if len(vs) > 200 { // forget the least used
		keys := recentLabels(vs, time.Now())
		for _, k := range keys[150:] {
			delete(vs, k)
		}
	}
	saveCache("goto-recent", vs)
}

// recentLabels are the labels by use, a trip counting less the older it is
// (half a week on).
func recentLabels(vs map[string]visit, now time.Time) []string {
	score := func(v visit) float64 { return float64(v.N) * math.Exp2(-now.Sub(v.At).Hours()/84) }
	var ks []string
	for k := range vs {
		ks = append(ks, k)
	}
	slices.SortFunc(ks, func(a, b string) int { return cmp.Compare(score(vs[b]), score(vs[a])) })
	return ks
}

// withRecent puts the most used of es and find first, marked, and the
// rest of es after them.
func withRecent(es, find []gotoEntry) []gotoEntry {
	vs, _, _ := loadCache[map[string]visit]("goto-recent")
	if len(vs) == 0 {
		return es
	}
	by := map[string]gotoEntry{}
	for _, e := range append(slices.Clip(find), es...) {
		by[e.label] = e
	}
	var top []gotoEntry
	took := map[string]bool{}
	for _, k := range recentLabels(vs, time.Now()) {
		if e, ok := by[k]; ok && len(top) < recentShown {
			e.dot = sFaint.Render("↺")
			top, took[k] = append(top, e), true
		}
	}
	for _, e := range es {
		if !took[e.label] {
			top = append(top, e)
		}
	}
	return top
}
