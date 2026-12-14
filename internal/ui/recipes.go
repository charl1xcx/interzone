package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/config"
)

// ── Recipes ────────────────────────────────────────────────────────
//
// ctrl+k › "Record a recipe" notes the keys pressed from then on; ctrl+k
// again, a name typed and "Save the recipe as …" keeps them. The recipe
// is then in ctrl+k, for every server, and presses the same keys again.
// Like ., it stops at a form: what's typed to be sure isn't typed for you.

type recipeKey struct {
	Code rune
	Mod  tea.KeyMod `json:",omitempty"`
	Text string     `json:",omitempty"`
}

func recipesFile() string { return filepath.Join(config.Dir(), "recipes.json") }

func loadRecipes() map[string][]recipeKey {
	out := map[string][]recipeKey{}
	if b, err := os.ReadFile(recipesFile()); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

func saveRecipes(rs map[string][]recipeKey) error {
	b, _ := json.MarshalIndent(rs, "", "  ")
	if err := os.MkdirAll(config.Dir(), 0o700); err != nil {
		return err
	}
	return os.WriteFile(recipesFile(), b, 0o600)
}

// noteRecipe keeps a key while a recipe is being recorded.
func (a *App) noteRecipe(k tea.KeyPressMsg) {
	if a.recording != nil && !a.replaying {
		*a.recording = append(*a.recording, recipeKey{k.Code, k.Mod, k.Text})
	}
}

// recipeEntries are ctrl+k's: start or save a recording, and the recipes.
func (a *App) recipeEntries() []gotoEntry {
	if a.recording != nil {
		name := strings.TrimSpace(a.gotoIn.Value())
		if name == "" {
			return []gotoEntry{{label: "Recipe › type its name, then save it", recipe: "save:"}}
		}
		return []gotoEntry{{label: "Recipe › save as “" + name + "”", recipe: "save:" + name}, {label: "Recipe › stop recording, keep nothing", recipe: "drop:"}}
	}
	es := []gotoEntry{{label: "Recipe › record a recipe", recipe: "record:"}}
	rs := loadRecipes()
	names := make([]string, 0, len(rs))
	for n := range rs {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		es = append(es, gotoEntry{label: "Recipe › " + n, recipe: "run:" + n}, gotoEntry{label: "Recipe › forget " + n, recipe: "forget:" + n})
	}
	return es
}

// runRecipeEntry does what a recipe entry says.
func (a *App) runRecipeEntry(e gotoEntry) (tea.Model, tea.Cmd) {
	verb, name, _ := strings.Cut(e.recipe, ":")
	rs := loadRecipes()
	switch verb {
	case "record":
		a.recording = &[]recipeKey{}
		a.status = ""
	case "drop":
		a.recording = nil
		a.status = sMuted.Render("recording stopped")
	case "save":
		// The keys up to the ctrl+k that opened this box: the rest saved it.
		keys := *a.recording
		last := len(keys) - 1
		for last > 0 && !(keys[last].Code == 'k' && keys[last].Mod == tea.ModCtrl) {
			last--
		}
		rs[name] = keys[:max(0, last)]
		a.recording = nil
		a.status = sGood.Render("✓ recipe “" + name + "” saved, " + plural(len(rs[name]), "key") + " · ctrl+k runs it")
		if err := saveRecipes(rs); err != nil {
			a.status = sBad.Render("✗ " + err.Error())
		}
	case "forget":
		delete(rs, name)
		a.status = sMuted.Render("recipe “" + name + "” forgotten")
		if err := saveRecipes(rs); err != nil {
			a.status = sBad.Render("✗ " + err.Error())
		}
	case "run":
		return a.runRecipe(name, rs[name])
	}
	return a, nil
}

// runRecipe presses the recipe's keys, up to a form.
func (a *App) runRecipe(name string, keys []recipeKey) (tea.Model, tea.Cmd) {
	a.replaying = true
	defer func() { a.replaying = false }()
	var cmds []tea.Cmd
	for i, k := range keys {
		_, cmd := a.Update(tea.KeyPressMsg{Code: k.Code, Mod: k.Mod, Text: k.Text})
		cmds = append(cmds, cmd)
		if f, ok := a.cur().(formHolder); ok && f.activeForm() != nil && !a.gotoOpen && i < len(keys)-1 {
			a.status = sWarn.Render("recipe “"+name+"” stopped at a form") + sMuted.Render(": the rest is yours to type")
			return a, tea.Batch(cmds...)
		}
	}
	a.status = sGood.Render("✓ recipe “" + name + "” done")
	return a, tea.Batch(cmds...)
}
