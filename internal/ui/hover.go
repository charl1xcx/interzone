package ui

import "strings"

// ── Hover help ─────────────────────────────────────────────────────
//
// The mouse resting on a header badge, a key or a column's title says
// what it is in the status line.

var hoverTips = map[string]string{
	"ONLINE":         "installs download from the internet as usual",
	"BLACKOUT-READY": "installs come from the mirrors and bundles, for when the internet is cut",
	"IPFS":           "installs come over IPFS",
	"READ-ONLY":      "read-only: interzone changes nothing on the server · alt+r turns it off",
	"SHARING":        "screen-share: names, IPs and tokens are dotted out · alt+p turns it off",
	"health":         "whether the server answers, and its certificate's days left · alt+s for every server",
	"weather":        "the server as the sky: sun while it answers quickly, cloud when slow, rain while down",
	"others":         "your other servers: green answers, red doesn't · alt+s switches",
	"vitals":         "the host's CPU, memory and fullest disk, from the Dashboard's last read",
}

// hoverTip marks s as having a hover tip.
func hoverTip(name, s string) string {
	if s == "" {
		return ""
	}
	return mark("tip:"+name, s)
}

// hoverText is what ids, under the mouse, are; "" when nothing.
func (a *App) hoverText(ids []string) string {
	for _, id := range ids {
		kind, v, _ := strings.Cut(id, ":")
		switch kind {
		case "tip":
			return hoverTips[v]
		case "col":
			return "click sorts by " + v + "; again reverses it"
		case "key":
			for _, k := range a.cur().keys() {
				if k[0] == v {
					return shownKey(v) + ": " + k[1] + " · a click presses it"
				}
			}
		}
	}
	return ""
}
