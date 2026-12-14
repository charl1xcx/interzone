package ui

import "slices"

// ── Past text ──────────────────────────────────────────────────────
//
// What a form's text fields held when it was sent is kept, 10 a field,
// newest first, per server; alt+↑ and alt+↓ in the field go through it.
// Secrets and "Type x to confirm" fields aren't kept.

const recallKept = 10

func loadRecall() map[string][]string {
	m, _, _ := loadCache[map[string][]string]("field-history")
	if m == nil {
		m = map[string][]string{}
	}
	return m
}

// keepRecall notes the form's text as it's sent.
func (f *form) keepRecall() {
	m, changed := loadRecall(), false
	for _, fl := range f.fields {
		v := fl.input.Value()
		if fl.kind != fText || v == "" || fl.confirmWord() != "" || !fl.visible() {
			continue
		}
		m[fl.key] = append([]string{v}, slices.DeleteFunc(m[fl.key], func(s string) bool { return s == v })...)[:min(recallKept, len(m[fl.key])+1)]
		changed = true
	}
	if changed {
		saveCache("field-history", m)
	}
}

// recall puts the field's dir-th older (dir 1) or newer (-1) past text in
// it; past the newest it's empty again.
func (fl *field) recall(dir int) {
	past := loadRecall()[fl.key]
	if len(past) == 0 {
		return
	}
	fl.recalled = max(-1, min(len(past)-1, fl.recalled+dir))
	if fl.recalled < 0 {
		fl.input.SetValue("")
		return
	}
	fl.input.SetValue(past[fl.recalled])
	fl.input.CursorEnd()
}
