package ui

import "time"

// certState is what a certificate's warning is about, for a snooze
// "until it changes": expiring and expired are different news.
func certState(left time.Duration) string {
	if left < 0 {
		return "expired"
	}
	return "expiring"
}

func snoozed(kind, state string) bool { return false }
