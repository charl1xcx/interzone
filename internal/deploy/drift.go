package deploy

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"interzone/internal/config"
)

// Drift is where the server and interzone's idea of it part ways, so a
// change made by hand is found before the next Update quietly undoes it.
type Drift struct {
	Since     time.Time // the last install interzone recorded; zero without one
	Pending   []string  // vars.yml keys interzone's setup changed since then: the next Update applies them
	HandEdits []string  // keys of vars.yml on this computer that differ from what interzone wrote: the next Update overwrites them
	Server    []string  // on the server since then: "unit …", "file …" or "container …" started by hand
	ServerErr string
}

// varsKeys splits vars.yml into its top-level keys, each with its lines.
func varsKeys(s string) map[string]string {
	out := map[string]string{}
	key := ""
	for line := range strings.Lines(s) {
		if line != "" && !strings.ContainsAny(line[:1], " \t#-\n") {
			if k, _, ok := strings.Cut(line, ":"); ok {
				key = strings.TrimSpace(k)
			}
		}
		if key != "" && strings.TrimSpace(line) != "" && !strings.HasPrefix(strings.TrimSpace(line), "#") {
			out[key] += strings.TrimRight(line, "\n") + "\n"
		}
	}
	return out
}

// changedKeys are the keys a and b don't agree on, sorted.
func changedKeys(a, b string) []string {
	ka, kb := varsKeys(a), varsKeys(b)
	var out []string
	for k, v := range ka {
		if kb[k] != v {
			out = append(out, k)
		}
	}
	for k := range kb {
		if _, ok := ka[k]; !ok {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

func renderVars(c *config.Config) (string, error) {
	cert, key, err := certFiles(c)
	if err != nil {
		return "", err
	}
	fixed := c.Clone()
	fixed.RenameOld(c.PlaybookDir)
	return fixed.VarsYAML(config.MigrationVersion(c.PlaybookDir), cert, key), nil
}

// LocalDrift compares interzone's setup, the last install's and the
// vars.yml on this computer.
func LocalDrift(c *config.Config) (Drift, error) {
	var d Drift
	now, err := renderVars(c)
	if err != nil {
		return d, err
	}
	b, err := os.ReadFile(filepath.Join(c.PlaybookDir, "inventory", "host_vars", c.HostName(), "vars.yml"))
	if err != nil {
		return d, fmt.Errorf("there's no vars.yml yet: install first")
	}
	written := now
	if h := History(); len(h) > 0 {
		if last, err := config.LoadFile(filepath.Join(h[0].Dir, "config.json")); err == nil {
			last.PlaybookDir = c.PlaybookDir
			if then, err := renderVars(last); err == nil {
				d.Since, written = h[0].Time, then
				d.Pending = changedKeys(then, now)
			}
		}
	}
	// Keys interzone changed itself aren't hand edits, even before an Update.
	for _, k := range changedKeys(written, string(b)) {
		if !slices.Contains(d.Pending, k) {
			d.HandEdits = append(d.HandEdits, k)
		}
	}
	return d, nil
}

const driftScript = `T=$1
find /etc/systemd/system -maxdepth 1 -name 'matrix-*' -newermt "@$T" -printf 'unit %f\n' 2>/dev/null
find /matrix -maxdepth 4 -type f \( -name '*.yaml' -o -name '*.yml' -o -name '*.toml' -o -name '*.conf' -o -name '*.env' -o -name 'env-*' -o -name 'config.json' \) \
  -not -path '*/data/*' -not -path '*/media-store/*' -not -path '*/interzone-backups/*' -newermt "@$T" -printf 'file %p\n' 2>/dev/null | sort | head -40
for c in $(docker ps --format '{{.Names}}' 2>/dev/null | grep '^matrix-'); do
  [ -e "/etc/systemd/system/$c.service" ] || echo "container $c"
done
`

// ServerDrift lists what changed on the server since the install at
// since: matrix-* units and config files, and matrix-* containers that no
// unit runs.
func ServerDrift(ctx context.Context, t config.Target, since time.Time) ([]string, error) {
	cmd := targetCmd(ctx, t, asRoot("sh -c "+shellQuote(driftScript)+" drift "+fmt.Sprint(since.Unix())))
	cmd.Stdin = strings.NewReader(t.BecomePass + "\n")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s", lastLine(stderr.String(), err))
	}
	var lines []string
	for l := range strings.Lines(string(out)) {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	return lines, nil
}
