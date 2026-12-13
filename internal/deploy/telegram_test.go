package deploy

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"interzone/internal/config"
)

const tgExport = `{"name": "Night owls", "type": "private_supergroup", "id": 42, "messages": [
 {"id": 1, "type": "service", "date": "2021-03-04T12:00:00", "actor": "Sara", "action": "create_group", "title": "Night owls"},
 {"id": 2, "type": "message", "date": "2021-03-04T12:30:45", "from": "Sara", "text": "hello <all>"},
 {"id": 3, "type": "message", "date": "2021-03-04T12:31:00", "from": "Tom", "reply_to_message_id": 2,
  "text": [{"type": "bold", "text": "hi"}, " see ", {"type": "text_link", "text": "this", "href": "https://example.net/x"}]},
 {"id": 4, "type": "message", "date": "2021-03-04T12:32:00", "from": "Tom", "photo": "photos/p1.jpg", "width": 2, "height": 1, "text": "a cat"},
 {"id": 5, "type": "message", "date": "2021-03-04T12:33:00", "from": "Sara", "file": "files/big.bin", "file_name": "big.bin", "text": ""},
 {"id": 6, "type": "message", "date": "2021-03-04T12:34:00", "from": "Sara", "file": "(File not included. Change data exporting settings to download.)", "text": ""}
]}`

// A Telegram export becomes a room: each message with who and when,
// replies quoted, links kept, the photo uploaded, a file over the limit
// noted, and a rate limit waited out.
func TestImportTelegram(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "result.json"), []byte(tgExport), 0o600)
	_ = os.MkdirAll(filepath.Join(dir, "photos"), 0o700)
	_ = os.MkdirAll(filepath.Join(dir, "files"), 0o700)
	_ = os.WriteFile(filepath.Join(dir, "photos", "p1.jpg"), []byte("jpeg"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "files", "big.bin"), make([]byte, 2000), 0o600)

	e, err := ReadTGExport(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := e.Summary(); got != "6 messages from 2 people, 2 photos and files, 2021-03-04 to 2021-03-04" {
		t.Errorf("summary %q", got)
	}

	var mu sync.Mutex
	var sent []map[string]any
	var room map[string]any
	limited, lifted := false, false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		b, _ := io.ReadAll(r.Body)
		switch {
		case r.URL.Path == "/_matrix/client/v3/account/whoami":
			_, _ = io.WriteString(w, `{"user_id": "@admin:example.org"}`)
		case strings.HasSuffix(r.URL.Path, "/override_ratelimit"):
			lifted = r.Method == "POST"
			_, _ = io.WriteString(w, `{}`)
		case r.URL.Path == "/_matrix/client/v1/media/config":
			_, _ = io.WriteString(w, `{"m.upload.size": 1000}`)
		case r.URL.Path == "/_matrix/client/v3/createRoom":
			_ = json.Unmarshal(b, &room)
			_, _ = io.WriteString(w, `{"room_id": "!new:example.org"}`)
		case r.URL.Path == "/_matrix/media/v3/upload":
			if r.Header.Get("Content-Type") != "image/jpeg" || string(b) != "jpeg" {
				t.Errorf("upload %s %q", r.Header.Get("Content-Type"), b)
			}
			_, _ = io.WriteString(w, `{"content_uri": "mxc://example.org/p1"}`)
		case strings.HasPrefix(r.URL.Path, "/_matrix/client/v3/rooms/!new:example.org/send/m.room.message/"):
			if !limited {
				limited = true
				w.WriteHeader(429)
				_, _ = io.WriteString(w, `{"errcode": "M_LIMIT_EXCEEDED", "retry_after_ms": 10}`)
				return
			}
			var m map[string]any
			_ = json.Unmarshal(b, &m)
			sent = append(sent, m)
			_, _ = io.WriteString(w, `{"event_id": "$x"}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	c := config.Default()
	c.Domain, c.Homeserver, c.APIOnly, c.APIBase, c.APIToken = "example.org", "synapse", true, srv.URL, "tok"
	var last int
	res, err := ImportTelegram(t.Context(), c, &AdminLogin{}, e, TGImport{Alias: "#owls", Invite: []string{"@tom:example.org"}}, func(d, n int) { last = d })
	if err != nil {
		t.Fatal(err)
	}
	if res.Room != "!new:example.org" || res.Alias != "#owls:example.org" || res.Sent != 6 || res.Files != 1 || len(res.Skipped) != 1 || last != 6 || lifted {
		t.Errorf("%+v last %d, rate limit still lifted %v", res, last, lifted)
	}
	if room["name"] != "Night owls" || room["preset"] != "public_chat" || room["room_alias_name"] != "owls" {
		t.Errorf("room %v", room)
	}
	body := func(i int) string { return sent[i]["body"].(string) }
	if sent[0]["msgtype"] != "m.notice" || !strings.Contains(body(0), "Sara create group Night owls · 2021-03-04 12:00") {
		t.Errorf("service: %v", sent[0])
	}
	if body(1) != "Sara · 2021-03-04 12:30\nhello <all>" || !strings.Contains(sent[1]["formatted_body"].(string), "hello &lt;all&gt;") {
		t.Errorf("text: %v", sent[1])
	}
	if !strings.Contains(body(2), "> Sara: hello <all>") || !strings.Contains(body(2), "hi see this (https://example.net/x)") ||
		!strings.Contains(sent[2]["formatted_body"].(string), `<b>hi</b> see <a href="https://example.net/x">this</a>`) {
		t.Errorf("reply: %v", sent[2])
	}
	if sent[3]["msgtype"] != "m.image" || sent[3]["url"] != "mxc://example.org/p1" || sent[3]["filename"] != "p1.jpg" || !strings.HasSuffix(body(3), "a cat") {
		t.Errorf("photo: %v", sent[3])
	}
	if sent[4]["msgtype"] != "m.text" || !strings.Contains(body(4), "big.bin is 2.0 KB, over") {
		t.Errorf("too big: %v", sent[4])
	}
	if !strings.Contains(body(5), "[a file the export left out]") {
		t.Errorf("left out: %v", sent[5])
	}
}
