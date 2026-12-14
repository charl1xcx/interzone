package deploy

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"interzone/internal/config"
	"interzone/internal/logx"
)

// A Telegram group's export (Telegram Desktop › Export chat history,
// JSON), made into a Matrix room: each message sent with who wrote it and
// when, photos and files uploaded, replies quoted. Telegram's people
// aren't Matrix accounts, so the room's admin sends it all; their names
// lead each message.

// TGExport is a chat as Telegram Desktop exports it.
type TGExport struct {
	Name     string      `json:"name"`
	Type     string      `json:"type"`
	ID       int64       `json:"id"`
	Messages []TGMessage `json:"messages"`
	Dir      string      `json:"-"` // where its files are
}

// TGMessage is one message of the export.
type TGMessage struct {
	ID        int             `json:"id"`
	Type      string          `json:"type"` // "message" or "service"
	Date      string          `json:"date"` // the exporter's clock, e.g. 2021-03-04T12:30:45
	From      string          `json:"from"`
	Actor     string          `json:"actor"`
	Action    string          `json:"action"`
	Members   []string        `json:"members"`
	Title     string          `json:"title"`
	Text      json.RawMessage `json:"text"`
	Photo     string          `json:"photo"`
	File      string          `json:"file"`
	FileName  string          `json:"file_name"`
	MimeType  string          `json:"mime_type"`
	MediaType string          `json:"media_type"`
	Width     int             `json:"width"`
	Height    int             `json:"height"`
	ReplyTo   int             `json:"reply_to_message_id"`
	Forwarded string          `json:"forwarded_from"`
}

// ReadTGExport reads result.json, given it or its folder.
func ReadTGExport(path string) (*TGExport, error) {
	path = strings.TrimSpace(path)
	if strings.HasPrefix(path, "~/") {
		home, _ := os.UserHomeDir()
		path = filepath.Join(home, path[2:])
	}
	if st, err := os.Stat(path); err == nil && st.IsDir() {
		path = filepath.Join(path, "result.json")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("no Telegram export there: %w", err)
	}
	var e TGExport
	if err := json.Unmarshal(b, &e); err != nil {
		return nil, fmt.Errorf("%s isn't a Telegram export in JSON: %w", filepath.Base(path), err)
	}
	if len(e.Messages) == 0 {
		if strings.Contains(string(b[:min(len(b), 2000)]), `"chats"`) {
			return nil, fmt.Errorf("that's a whole-account export: export the one group instead (its ⋮ menu › Export chat history, JSON)")
		}
		return nil, fmt.Errorf("the export has no messages")
	}
	e.Dir = filepath.Dir(path)
	return &e, nil
}

// Summary says what's in the export.
func (e *TGExport) Summary() string {
	people := map[string]bool{}
	media := 0
	for _, m := range e.Messages {
		if m.From != "" {
			people[m.From] = true
		}
		if e.mediaPath(m) != "" {
			media++
		}
	}
	first, last := e.Messages[0].Date, e.Messages[len(e.Messages)-1].Date
	return fmt.Sprintf("%d messages from %d people, %d photos and files, %s to %s", len(e.Messages), len(people), media, first[:min(10, len(first))], last[:min(10, len(last))])
}

// mediaPath is the message's photo or file, if the export has it.
func (e *TGExport) mediaPath(m TGMessage) string {
	p := cmp.Or(m.Photo, m.File)
	if p == "" || strings.HasPrefix(p, "(") { // "(File not included. …)"
		return ""
	}
	return filepath.Join(e.Dir, filepath.FromSlash(p))
}

// tgText flattens Telegram's text, a string or a list of strings and
// styled pieces, as plain text and as HTML.
func tgText(raw json.RawMessage) (plain, htm string) {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, strings.ReplaceAll(html.EscapeString(s), "\n", "<br>")
	}
	var parts []json.RawMessage
	_ = json.Unmarshal(raw, &parts)
	var p, h strings.Builder
	for _, part := range parts {
		var piece struct {
			Type, Text, Href string
		}
		if json.Unmarshal(part, &s) == nil {
			piece.Text = s
		} else {
			_ = json.Unmarshal(part, &piece)
		}
		t := strings.ReplaceAll(html.EscapeString(piece.Text), "\n", "<br>")
		p.WriteString(piece.Text)
		switch piece.Type {
		case "bold":
			t = "<b>" + t + "</b>"
		case "italic":
			t = "<i>" + t + "</i>"
		case "underline":
			t = "<u>" + t + "</u>"
		case "strikethrough":
			t = "<del>" + t + "</del>"
		case "code":
			t = "<code>" + t + "</code>"
		case "pre":
			t = "<pre><code>" + t + "</code></pre>"
		case "spoiler":
			t = "<span data-mx-spoiler>" + t + "</span>"
		case "link":
			t = `<a href="` + html.EscapeString(piece.Text) + `">` + t + "</a>"
		case "text_link":
			t = `<a href="` + html.EscapeString(piece.Href) + `">` + t + "</a>"
			if piece.Href != "" && piece.Href != piece.Text {
				p.WriteString(" (" + piece.Href + ")")
			}
		}
		h.WriteString(t)
	}
	return p.String(), h.String()
}

// tgContent is the Matrix message for m, but for its file: who wrote it
// and when, then any reply quoted, forward noted and the text.
func tgContent(m TGMessage, byID map[int]TGMessage) map[string]any {
	when := strings.Replace(m.Date, "T", " ", 1)
	when = when[:min(16, len(when))]
	if m.Type == "service" {
		what := strings.TrimSpace(strings.Join(append([]string{m.Actor, strings.ReplaceAll(m.Action, "_", " "), m.Title}, m.Members...), " "))
		return map[string]any{"msgtype": "m.notice", "body": what + " · " + when,
			"format": "org.matrix.custom.html", "formatted_body": "<i>" + html.EscapeString(what) + "</i> <sub>" + when + "</sub>"}
	}
	from := cmp.Or(m.From, "someone")
	text, htm := tgText(m.Text)
	body := from + " · " + when + "\n"
	hb := "<b>" + html.EscapeString(from) + "</b> <sub>" + when + "</sub><br>"
	if r, ok := byID[m.ReplyTo]; ok && m.ReplyTo != 0 {
		rt, _ := tgText(r.Text)
		if rs := []rune(rt); len(rs) > 80 {
			rt = string(rs[:80]) + "…"
		}
		who := cmp.Or(r.From, "someone")
		body += "> " + who + ": " + rt + "\n"
		hb += "<blockquote>↪ <b>" + html.EscapeString(who) + "</b>: " + html.EscapeString(rt) + "</blockquote>"
	}
	if m.Forwarded != "" {
		body += "(forwarded from " + m.Forwarded + ")\n"
		hb += "<i>forwarded from " + html.EscapeString(m.Forwarded) + "</i><br>"
	}
	if (m.Photo != "" || m.File != "") && text == "" && strings.HasPrefix(cmp.Or(m.Photo, m.File), "(") {
		text, htm = "[a file the export left out]", "<i>[a file the export left out]</i>"
	}
	return map[string]any{"msgtype": "m.text", "body": body + text, "format": "org.matrix.custom.html", "formatted_body": hb + htm}
}

// TGImport is where to put an export.
type TGImport struct {
	Name   string   // the room's name; "" is the group's
	Alias  string   // "" for none; with one, anyone with the link may join
	Invite []string // Matrix IDs
}

// TGResult is what an import made.
type TGResult struct {
	Room, Alias string
	Sent, Files int
	Skipped     []string // files that couldn't go: too big, missing
}

// matrixClient speaks the client API as the admin.
type matrixClient struct {
	base, token string
	http        *http.Client
}

func (mc *matrixClient) do(ctx context.Context, method, path, ctype string, body []byte, out any) error {
	for try := 0; ; try++ {
		req, err := http.NewRequestWithContext(ctx, method, mc.base+path, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+mc.token)
		req.Header.Set("Content-Type", cmp.Or(ctype, "application/json"))
		resp, err := mc.http.Do(req)
		if err != nil {
			if try < 3 && ctx.Err() == nil {
				time.Sleep(time.Duration(try+1) * 2 * time.Second)
				continue
			}
			return err
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		var e struct {
			Errcode    string `json:"errcode"`
			Error      string `json:"error"`
			RetryAfter int    `json:"retry_after_ms"`
		}
		_ = json.Unmarshal(b, &e)
		switch {
		case resp.StatusCode == 429 && try < 20:
			select {
			case <-time.After(time.Duration(max(e.RetryAfter, 500)) * time.Millisecond):
			case <-ctx.Done():
				return ctx.Err()
			}
			continue
		case resp.StatusCode >= 500 && try < 3:
			time.Sleep(time.Duration(try+1) * 2 * time.Second)
			continue
		case resp.StatusCode >= 300:
			return fmt.Errorf("%s %s: %s", method, strings.SplitN(path, "?", 2)[0], cmp.Or(e.Error, e.Errcode, resp.Status))
		}
		if out != nil {
			return json.Unmarshal(b, out)
		}
		return nil
	}
}

func (mc *matrixClient) json(ctx context.Context, method, path string, in, out any) error {
	b, _ := json.Marshal(in)
	return mc.do(ctx, method, path, "", b, out)
}

// adminClient is the client API as the admin: the pasted token, or the
// session the admin script keeps, opened first if need be.
func adminClient(ctx context.Context, c *config.Config, login *AdminLogin) (*matrixClient, error) {
	tok := login.Token
	if tok == "" && c.APIToken != "" && AdminAPIOpen(c) {
		tok = c.APIToken
	}
	if tok == "" {
		if _, err := adminCall(ctx, c, login, map[string]any{"op": "call", "method": "GET", "path": "/_matrix/client/v3/account/whoami"}); err != nil {
			return nil, err
		}
		tok = cmp.Or(login.Token, c.APIToken)
	}
	if tok == "" {
		return nil, fmt.Errorf("no admin session to send as: open Users once")
	}
	tr := &http.Transport{Proxy: http.ProxyFromEnvironment}
	if c.SSL.Mode == "selfsigned" {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}
	return &matrixClient{base: adminAPIBase(c), token: tok, http: &http.Client{Transport: logx.Transport(tr), Timeout: 10 * time.Minute}}, nil
}

// ImportTelegram makes e into a new room; progress hears how many of the
// messages are in.
func ImportTelegram(ctx context.Context, c *config.Config, login *AdminLogin, e *TGExport, opt TGImport, progress func(done, total int)) (res TGResult, err error) {
	if ReadOnly {
		return res, ErrReadOnly
	}
	defer func() {
		audit(c, login.User, "client API", "imported the Telegram group "+e.Name+" into "+cmp.Or(res.Alias, res.Room, "a new room"), err)
	}()
	mc, err := adminClient(ctx, c, login)
	if err != nil {
		return res, err
	}
	var me struct {
		UserID string `json:"user_id"`
	}
	if err := mc.json(ctx, "GET", "/_matrix/client/v3/account/whoami", nil, &me); err != nil {
		if login.Token == "" || mc.token != login.Token {
			return res, err
		}
		login.Token = "" // the kept session ended: open a new one
		if mc, err = adminClient(ctx, c, login); err != nil {
			return res, err
		}
		if err := mc.json(ctx, "GET", "/_matrix/client/v3/account/whoami", nil, &me); err != nil {
			return res, err
		}
	}
	// Thousands of messages in a row: lift the admin's rate limit while it lasts.
	if c.Homeserver == "synapse" {
		rl := "/_synapse/admin/v1/users/" + url.PathEscape(me.UserID) + "/override_ratelimit"
		if mc.json(ctx, "POST", rl, map[string]int{"messages_per_second": 0, "burst_count": 0}, nil) == nil {
			defer mc.json(context.WithoutCancel(ctx), "DELETE", rl, nil, nil)
		}
	}
	var limits struct {
		Max int64 `json:"m.upload.size"`
	}
	_ = mc.json(ctx, "GET", "/_matrix/client/v1/media/config", nil, &limits)

	room := map[string]any{"name": cmp.Or(opt.Name, e.Name), "preset": "private_chat", "invite": opt.Invite,
		"topic": "Imported from Telegram: " + e.Summary() + ". Times are as Telegram showed them to whoever exported it."}
	if opt.Alias != "" {
		room["preset"], room["room_alias_name"] = "public_chat", strings.TrimPrefix(strings.SplitN(opt.Alias, ":", 2)[0], "#")
	}
	var made struct {
		RoomID string `json:"room_id"`
	}
	if err := mc.json(ctx, "POST", "/_matrix/client/v3/createRoom", room, &made); err != nil {
		return res, err
	}
	res.Room = made.RoomID
	if opt.Alias != "" {
		res.Alias = "#" + room["room_alias_name"].(string) + ":" + c.Domain
	}
	slog.Info("telegram import started", "room", res.Room, "messages", len(e.Messages))

	byID := map[int]TGMessage{}
	for _, m := range e.Messages {
		byID[m.ID] = m
	}
	for i, m := range e.Messages {
		content := tgContent(m, byID)
		if p := e.mediaPath(m); p != "" {
			if f, skip := e.upload(ctx, mc, m, p, limits.Max); skip != "" {
				res.Skipped = append(res.Skipped, skip)
				content["body"] = content["body"].(string) + "\n[" + skip + "]"
				content["formatted_body"] = content["formatted_body"].(string) + "<br><i>[" + html.EscapeString(skip) + "]</i>"
			} else {
				for k, v := range f {
					content[k] = v
				}
				res.Files++
			}
		}
		txn := fmt.Sprintf("iztg-%d-%d", e.ID, m.ID) // a retried request isn't sent twice
		path := "/_matrix/client/v3/rooms/" + url.PathEscape(res.Room) + "/send/m.room.message/" + txn
		if err := mc.json(ctx, "PUT", path, content, nil); err != nil {
			return res, fmt.Errorf("after %d of %d messages: %w", i, len(e.Messages), err)
		}
		res.Sent++
		if progress != nil {
			progress(i+1, len(e.Messages))
		}
	}
	slog.Info("telegram import done", "room", res.Room, "sent", res.Sent, "files", res.Files, "skipped", len(res.Skipped))
	return res, nil
}

// upload puts m's file in the media repository, and says how the message
// carries it, or why it can't.
func (e *TGExport) upload(ctx context.Context, mc *matrixClient, m TGMessage, path string, limit int64) (map[string]any, string) {
	name := cmp.Or(m.FileName, filepath.Base(path))
	st, err := os.Stat(path)
	if err != nil {
		return nil, name + " isn't in the export folder"
	}
	if limit > 0 && st.Size() > limit {
		return nil, fmt.Sprintf("%s is %s, over this server's %s limit", name, HumanSize(st.Size()), HumanSize(limit))
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, name + ": " + err.Error()
	}
	ctype := cmp.Or(m.MimeType, mime.TypeByExtension(strings.ToLower(filepath.Ext(path))), "application/octet-stream")
	var up struct {
		URI string `json:"content_uri"`
	}
	if err := mc.do(ctx, "POST", "/_matrix/media/v3/upload?filename="+url.QueryEscape(name), ctype, b, &up); err != nil {
		return nil, name + " didn't upload: " + err.Error()
	}
	info := map[string]any{"mimetype": ctype, "size": len(b)}
	if m.Width > 0 {
		info["w"], info["h"] = m.Width, m.Height
	}
	kind := "m.file"
	switch {
	case m.Photo != "", m.MediaType == "sticker", strings.HasPrefix(ctype, "image/"):
		kind = "m.image"
	case m.MediaType == "voice_message", strings.HasPrefix(ctype, "audio/"):
		kind = "m.audio"
	case strings.HasPrefix(ctype, "video/"):
		kind = "m.video"
	}
	return map[string]any{"msgtype": kind, "url": up.URI, "info": info, "filename": name}, ""
}
