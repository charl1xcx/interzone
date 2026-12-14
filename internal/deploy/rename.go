package deploy

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"

	"interzone/internal/config"
)

// Renaming: someone's display name, a room's name or its topic. The audit
// log keeps what it was, quoted, so u can put it back.

// Renames are what can be renamed, by the word the audit log uses.
var renames = map[string]struct{ event, key string }{
	"room name": {"m.room.name", "name"},
	"topic":     {"m.room.topic", "topic"},
}

var undoRename = regexp.MustCompile(`^(\S+): (display name|room name|topic) ("(?:[^"\\]|\\.)*") → ("(?:[^"\\]|\\.)*")$`)

// Rename sets what (display name, room name or topic) of target, a user
// or room ID, from was to now. A room's is set as the admin account, which
// must be in it with the power to.
func Rename(ctx context.Context, c *config.Config, login *AdminLogin, target, what, was, now string) error {
	req := map[string]any{"op": "call", "method": "PUT", "audit": fmt.Sprintf("%s: %s %q → %q", target, what, was, now)}
	if what == "display name" {
		req["path"], req["body"] = "/_synapse/admin/v2/users/"+url.PathEscape(target), map[string]any{"displayname": now}
	} else {
		r, ok := renames[what]
		if !ok {
			return fmt.Errorf("%q can't be renamed", what)
		}
		req["path"], req["body"] = "/_matrix/client/v3/rooms/"+url.PathEscape(target)+"/state/"+r.event+"/", map[string]any{r.key: now}
	}
	_, err := adminCall(ctx, c, login, req)
	return err
}

// renameUndo is undo's for a rename.
func renameUndo(c *config.Config, what string) (string, func(ctx context.Context, login *AdminLogin) error) {
	m := undoRename.FindStringSubmatch(what)
	if m == nil {
		return "", nil
	}
	was, err1 := strconv.Unquote(m[3])
	now, err2 := strconv.Unquote(m[4])
	if err1 != nil || err2 != nil {
		return "", nil
	}
	return fmt.Sprintf("%s's %s back to %q", m[1], m[2], was),
		func(ctx context.Context, l *AdminLogin) error { return Rename(ctx, c, l, m[1], m[2], now, was) }
}
