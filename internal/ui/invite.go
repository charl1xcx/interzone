package ui

import (
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"rsc.io/qr"

	"interzone/internal/config"
)

// ── Manage › Invite card ───────────────────────────────────────────
//
// A page to print and cut into four cards for people who aren't
// technical: a QR code to the mirror's Android apps (which work when app
// stores don't), the server's name to type into the app, and the sign-up
// token, in Persian and English. Only MAS's sign-up token is printed:
// Conduit's family uses the admin password as its registration token.

// appsPage is where the mirror keeps Android apps (interzone-mirror's
// images/apps.py).
const appsPage = config.SelfHostedMirror + "/apps/"

// qrSVG draws text as a QR code in SVG, one unit a module, with the
// quiet zone the standard asks for.
func qrSVG(text string) (string, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	n := code.Size + 8
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges"><rect width="%d" height="%d" fill="#fff"/><path fill="#000" d="`, n, n, n, n)
	for y := range code.Size {
		for x := range code.Size {
			if code.Black(x, y) {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+4, y+4)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String(), nil
}

// qrBlocks draws text's QR code in half blocks, two modules a line, dark
// on light whatever the theme, with the quiet zone scanners need.
func qrBlocks(text string) (string, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return "", err
	}
	const quiet = 2
	n := code.Size + 2*quiet
	light := func(x, y int) bool {
		x, y = x-quiet, y-quiet
		return x < 0 || y < 0 || x >= code.Size || y >= code.Size || !code.Black(x, y)
	}
	paint := lipgloss.NewStyle().Foreground(lipgloss.Color("#ffffff")).Background(lipgloss.Color("#000000"))
	var lines []string
	for y := 0; y < n; y += 2 {
		var b strings.Builder
		for x := range n {
			top, bottom := light(x, y), y+1 < n && light(x, y+1)
			b.WriteString(map[[2]bool]string{{true, true}: "█", {true, false}: "▀", {false, true}: "▄", {false, false}: " "}[[2]bool{top, bottom}])
		}
		lines = append(lines, paint.Render(b.String()))
	}
	return strings.Join(lines, "\n"), nil
}

// inviteHTML is the printable page of four cards.
func inviteHTML(c *config.Config) (string, error) {
	code, err := qrSVG(appsPage)
	if err != nil {
		return "", err
	}
	domain := html.EscapeString(c.Domain)
	token := ""
	if c.Homeserver == "synapse" && c.RegistrationOpen() && c.SignupToken != "" {
		token = html.EscapeString(c.SignupToken)
	}
	fa := `<li>برنامه را نصب کنید: این کد را با دوربین گوشی بخوانید.</li>
<li>در برنامه، این نشانی سرور را وارد کنید: <b class="ltr">` + domain + `</b></li>`
	en := `<li>Scan the code to install an app.</li><li>In the app, enter the server <b>` + domain + `</b>.</li>`
	if token != "" {
		fa += `<li>حساب بسازید و این کد ثبت‌نام را وارد کنید: <b class="ltr">` + token + `</b></li>`
		en += `<li>Sign up with the token <b>` + token + `</b>.</li>`
	} else {
		fa += `<li>برای ساختن حساب، با مدیر سرور تماس بگیرید.</li>`
		en += `<li>Ask the server's admin for an account.</li>`
	}
	card := `<section><h1>به <span class="ltr">` + domain + `</span> بپیوندید</h1>
<div class="qr">` + code + `</div><p class="url ltr">` + appsPage + `</p>
<ol>` + fa + `</ol>
<ol dir="ltr" lang="en" class="en">` + en + `</ol></section>`
	return `<!DOCTYPE html>
<html lang="fa" dir="rtl"><head><meta charset="utf-8"><title>` + domain + `</title>
<style>
@page{size:A4;margin:8mm}body{margin:0;font-family:Vazirmatn,Tahoma,sans-serif}
main{display:grid;grid-template-columns:1fr 1fr;gap:0}
section{box-sizing:border-box;height:138mm;padding:6mm;border:1px dashed #999;overflow:hidden}
h1{font-size:15pt;margin:0 0 3mm}.qr{width:40mm;margin:0 auto}.url{text-align:center;font-size:8pt;margin:1mm 0}
ol{padding-inline-start:5mm;margin:2mm 0;font-size:10.5pt;line-height:1.6}.en{font-size:9pt;color:#333}
.ltr{direction:ltr;unicode-bidi:isolate;font-family:monospace}b.ltr{font-size:12pt}
</style></head><body><main>` + strings.Repeat(card, 4) + `</main></body></html>
`, nil
}

// saveInviteCard writes the page to ~/interzone-invite-<domain>.html.
func saveInviteCard(c *config.Config) tea.Cmd {
	cfg := *c.Clone()
	return func() tea.Msg {
		home, err := os.UserHomeDir()
		path := filepath.Join(home, "interzone-invite-"+cfg.Domain+".html")
		page := ""
		if err == nil {
			page, err = inviteHTML(&cfg)
		}
		if err == nil {
			err = os.WriteFile(path, []byte(page), 0o600)
		}
		if err != nil {
			return failNoteMsg("✗ invite card: " + err.Error())
		}
		return noteMsg("✓ Invite card saved to " + path + ": open it in a browser and print it")
	}
}
