package deploy

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"interzone/internal/config"
)

// ── Straight to the server ─────────────────────────────────────────
//
// The quick reads and admin calls run their command on the server over
// the shell (SSH, or none for this machine), not as a playbook: a
// playbook spends one to three seconds starting before it does anything.
// When the shell can't get there as root, they go back to the playbook,
// which reaches the server however its inventory says.

// direct is whether onServer is tried; off in tests, where the server
// would be this machine's.
var direct = !testing.Testing()

// ranMark is printed on stderr once the command is about to start as root.
const ranMark = "interzone: running"

// onServer runs command as root on the server, stdin after the sudo
// password. ran is false when it didn't start, for the playbook to try.
func onServer(ctx context.Context, c *config.Config, command, stdin string) (stdout, stderr string, ran bool, err error) {
	if !direct {
		return "", "", false, fmt.Errorf("not tried")
	}
	inner := "sh -c " + shellQuote("echo '"+ranMark+"' >&2; exec "+command)
	cmd := targetCmd(ctx, c.Target, asRoot(inner))
	cmd.Stdin = strings.NewReader(c.Target.BecomePass + "\n" + stdin)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err = cmd.Run()
	before, after, ran := strings.Cut(errb.String(), ranMark+"\n")
	if !ran {
		after = before
	}
	if err != nil {
		err = fmt.Errorf("%s", lastLine(after, err))
	}
	return out.String(), after, ran, err
}

// indent puts pre before each line of s that has text, for a script in a
// play's YAML.
func indent(s, pre string) string {
	lines := strings.SplitAfter(s, "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) != "" {
			lines[i] = pre + l
		}
	}
	return strings.Join(lines, "")
}
