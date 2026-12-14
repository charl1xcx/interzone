package ui

import (
	"regexp"
	"strings"
)

// ── Screen-share mode ──────────────────────────────────────────────
//
// alt+p hides what's personal on every screen, and in what alt+c copies:
// the middle of people's names in their IDs and emails, IP addresses
// past their first number, and access tokens past their prefix. Each mask
// is as long as what it hides, so nothing on screen moves.

var sharing bool

var (
	shareEmail = regexp.MustCompile(`\b([A-Za-z0-9._%+\-]+)@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}\b`)
	shareMXID  = regexp.MustCompile(`@([A-Za-z0-9._=\-/+]+):[A-Za-z0-9.\-]+`)
	shareIPv4  = regexp.MustCompile(`\b\d{1,3}(\.\d{1,3}){3}\b`)
	shareIPv6  = regexp.MustCompile(`\b[0-9a-fA-F]{1,4}(:[0-9a-fA-F]{0,4}){3,7}\b`)
	shareToken = regexp.MustCompile(`\b(syt|syr|mct|mat|mar|ghp|glpat)_[A-Za-z0-9_\-]{6,}`)
)

// dots is s with its characters from i to len-keep as •.
func dots(s string, from, keep int) string {
	r := []rune(s)
	for i := from; i < len(r)-keep; i++ {
		if r[i] != '.' && r[i] != ':' {
			r[i] = '•'
		}
	}
	return string(r)
}

// share hides what's personal in s, when sharing.
func share(s string) string {
	if !sharing {
		return s
	}
	s = shareToken.ReplaceAllStringFunc(s, func(t string) string { return dots(t, strings.Index(t, "_")+3, 0) })
	s = shareEmail.ReplaceAllStringFunc(s, func(e string) string {
		local, _, _ := strings.Cut(e, "@")
		return dots(local, 1, 1) + e[len(local):]
	})
	s = shareMXID.ReplaceAllStringFunc(s, func(id string) string {
		local, _, _ := strings.Cut(id, ":")
		return dots(local, 2, 1) + id[len(local):]
	})
	s = shareIPv4.ReplaceAllStringFunc(s, func(ip string) string { return dots(ip, strings.Index(ip, ".")+1, 0) })
	s = shareIPv6.ReplaceAllStringFunc(s, func(ip string) string {
		if strings.Count(ip, ":") < 4 && !strings.Contains(ip, "::") {
			return ip // a time like 12:30:45:00, not an address
		}
		return dots(ip, strings.Index(ip, ":")+1, 0)
	})
	return s
}
