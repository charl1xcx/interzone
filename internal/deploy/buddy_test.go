package deploy

import (
	"encoding/json"
	"strings"
	"testing"
)

// The runner's log shows each command; the vars carrying the buddy key
// and the friends' passwords must be hidden there.
func TestBuddyVarsRedacted(t *testing.T) {
	for _, k := range []string{"interzone_buddy_password", "interzone_guest_passwords"} {
		b, _ := json.Marshal(map[string]any{k: "s3cret"})
		if got := redact([]string{string(b)}); strings.Contains(got[0], "s3cret") {
			t.Fatalf("%s is logged", k)
		}
	}
}
