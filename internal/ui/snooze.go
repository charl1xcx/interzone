package ui

import (
	"time"

	"interzone/internal/config"
)

// ── Snoozing a problem ─────────────────────────────────────────────
//
// A problem Overview's card shows (the server down, its certificate, the
// disk, rooms needing care, a sign-up burst) can be snoozed: for an hour,
// a day, or until it changes. Snoozed, it leaves the card, and the
// header and the terminal's title stop shouting about it.

type snooze struct {
	Until time.Time `json:",omitzero"` // for a while; zero: until State changes
	State string    `json:",omitempty"`
}

var snoozeMem struct {
	server string
	m      map[string]snooze
}

// snoozes are this server's, read once.
func snoozes() map[string]snooze {
	if snoozeMem.m == nil || snoozeMem.server != config.Active() {
		m, _, _ := loadCache[map[string]snooze]("snooze")
		if m == nil {
			m = map[string]snooze{}
		}
		snoozeMem.server, snoozeMem.m = config.Active(), m
	}
	return snoozeMem.m
}

// snoozed is whether the problem kind, as it is now (state), is snoozed.
func snoozed(kind, state string) bool {
	s, ok := snoozes()[kind]
	switch {
	case !ok:
		return false
	case !s.Until.IsZero():
		return time.Now().Before(s.Until)
	}
	return s.State == state
}

// setSnooze snoozes kind for d, or until it changes from state (d 0), or
// wakes it (d < 0).
func setSnooze(kind, state string, d time.Duration) {
	m := snoozes()
	switch {
	case d < 0:
		delete(m, kind)
	case d == 0:
		m[kind] = snooze{State: state}
	default:
		m[kind] = snooze{Until: time.Now().Add(d)}
	}
	saveCache("snooze", m)
}

// certState is what a certificate's warning is about, for a snooze
// "until it changes": expiring and expired are different news.
func certState(left time.Duration) string {
	if left < 0 {
		return "expired"
	}
	return "expiring"
}
