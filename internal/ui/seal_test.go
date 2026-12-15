package ui

import (
	"fmt"
	"strings"
	"testing"
)

// A seal is the same for ever: people learn to know their server by it.
func TestSeal(t *testing.T) {
	if seal("Example.org") != seal("example.org") || seal("example.org") == seal("example.com") {
		t.Error("a seal should follow its domain alone")
	}
	var b strings.Builder
	for _, row := range seal("example.org") {
		for _, c := range row {
			fmt.Fprintf(&b, "%02x%02x%02x ", c.R, c.G, c.B)
		}
		b.WriteString("\n")
	}
	golden(t, "seal", b.String())
}
