package deploy

import (
	"testing"

	"interzone/internal/config"
)

// What the audit log says reads back as its undoing, or as nothing.
func TestUndoOf(t *testing.T) {
	c := config.Default()
	for what, want := range map[string]string{
		"@bob:example.org: made an admin":                      "@bob:example.org no longer an admin",
		"@bob:example.org: no longer an admin":                 "@bob:example.org an admin again",
		"@bob:example.org: reactivated":                        "@bob:example.org deactivated again",
		"@bob:example.org: deactivated":                        "", // a new password needed, without MAS
		"blocked the room !a:example.org":                      "the room !a:example.org unblocked",
		"unblocked the room !a:example.org":                    "the room !a:example.org blocked again",
		"created the sign-up token abc":                        "the sign-up token abc revoked",
		"revoked the sign-up token abc":                        "the sign-up token abc restored",
		"deleted the room !a:example.org":                      "",
		"@bob:example.org: deactivated, set a new password":    "",
		`@bob:example.org: display name "Bob" → "Bobby \"B\""`: `@bob:example.org's display name back to "Bob"`,
		`!a:example.org: topic "" → "Books"`:                   `!a:example.org's topic back to ""`,
	} {
		if got := UndoOf(c, what); got != want {
			t.Errorf("%q: %q, want %q", what, got, want)
		}
	}
}
