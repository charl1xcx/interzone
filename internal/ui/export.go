package ui

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// ── Export ─────────────────────────────────────────────────────────
//
// E on a list writes it as it's filtered and sorted, with the columns C
// shows (all of them, not only those that fit), to a CSV and a JSON file
// in the home folder.

// exportable is a list E can write: each row's cells in allCols' order,
// the first the name alone.
type exportable interface {
	colScreen
	exportRows() [][]string
}

// exportList writes the current screen's list, for E.
func (a *App) exportList(e exportable) tea.Cmd {
	screen, domain := a.cur().name(), a.cfg.Domain
	var cols []col
	var idx []int
	for i, c := range e.allCols() {
		if i == 0 || colShown(screen, c) {
			cols, idx = append(cols, c), append(idx, i)
		}
	}
	var rows [][]string
	for _, r := range e.exportRows() {
		row := make([]string, len(idx))
		for j, i := range idx {
			if i < len(r) {
				row[j] = strings.TrimSpace(ansi.Strip(r[i]))
			}
		}
		rows = append(rows, row)
	}
	return func() tea.Msg {
		home, err := os.UserHomeDir()
		if err != nil {
			return failNoteMsg("✗ export: " + err.Error())
		}
		base := filepath.Join(home, "interzone-"+strings.ToLower(strings.ReplaceAll(screen, " ", "-"))+"-"+domain+"-"+time.Now().Format("2006-01-02-1504"))
		if err := writeExport(base, cols, rows); err != nil {
			return failNoteMsg("✗ export: " + err.Error())
		}
		return noteMsg("✓ " + plural(len(rows), "row") + " saved to " + base + ".csv and .json")
	}
}

func writeExport(base string, cols []col, rows [][]string) error {
	f, err := os.OpenFile(base+".csv", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	w := csv.NewWriter(f)
	_ = w.Write(titles(cols))
	_ = w.WriteAll(rows) // flushes
	if err := errors.Join(w.Error(), f.Close()); err != nil {
		return err
	}
	objs := make([]map[string]string, len(rows))
	for i, r := range rows {
		objs[i] = map[string]string{}
		for j, c := range cols {
			objs[i][c.title] = r[j]
		}
	}
	b, _ := json.MarshalIndent(objs, "", "  ")
	return os.WriteFile(base+".json", append(b, '\n'), 0o600)
}
