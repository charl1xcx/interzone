package deploy

import (
	"context"
	"fmt"
	"regexp"

	"interzone/internal/config"
)

// Undoing a change from the audit log, read back from what it says. Only
// what can be put back as it was is: an admin made or unmade, a room
// blocked or unblocked, a sign-up token made, revoked or restored, and,
// where MAS keeps the password, someone deactivated or reactivated.
// Deleting can't be undone, nor reactivating on Synapse alone, which
// needs a new password: Users does that. Renames (rename.go) can be too.

var (
	undoUser  = regexp.MustCompile(`^(@[^\s:]+:\S+): (made an admin|no longer an admin|deactivated|reactivated)$`)
	undoRoom  = regexp.MustCompile(`^(un)?blocked the room (\S+)$`)
	undoToken = regexp.MustCompile(`^(created|revoked|restored) the sign-up token (\S+)$`)
)

// undo is how to undo what: what it does, and doing it; nil if it can't be.
func undo(c *config.Config, what string) (string, func(ctx context.Context, login *AdminLogin) error) {
	if m := undoUser.FindStringSubmatch(what); m != nil {
		user := m[1]
		var body map[string]any
		var desc string
		switch m[2] {
		case "made an admin":
			body, desc = map[string]any{"admin": false}, user+" no longer an admin"
		case "no longer an admin":
			body, desc = map[string]any{"admin": true}, user+" an admin again"
		case "deactivated":
			if !UsesMAS(c) {
				return "", nil
			}
			body, desc = map[string]any{"deactivated": false}, user+" reactivated"
		case "reactivated":
			body, desc = map[string]any{"deactivated": true}, user+" deactivated again"
		}
		return desc, func(ctx context.Context, l *AdminLogin) error { return UpdateUser(ctx, c, l, user, body) }
	}
	if m := undoRoom.FindStringSubmatch(what); m != nil {
		block := m[1] == "un"
		return fmt.Sprintf("the room %s %s", m[2], map[bool]string{true: "blocked again", false: "unblocked"}[block]),
			func(ctx context.Context, l *AdminLogin) error { return BlockRoom(ctx, c, l, m[2], block) }
	}
	if m := undoToken.FindStringSubmatch(what); m != nil {
		revoke := m[1] != "revoked"
		return fmt.Sprintf("the sign-up token %s %s", m[2], map[bool]string{true: "revoked", false: "restored"}[revoke]),
			func(ctx context.Context, _ *AdminLogin) error { return RevokeToken(ctx, c, m[2], revoke) }
	}
	return renameUndo(c, what)
}

// UndoOf says what undoing a change would do, "" if it can't be undone.
func UndoOf(c *config.Config, what string) string {
	desc, _ := undo(c, what)
	return desc
}

// Undo puts a change back as it was; it's itself in the audit log.
func Undo(ctx context.Context, c *config.Config, login *AdminLogin, what string) error {
	_, do := undo(c, what)
	if do == nil {
		return fmt.Errorf("%q can't be undone", what)
	}
	return do(ctx, login)
}
