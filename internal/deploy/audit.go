package deploy

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"interzone/internal/config"
)

// The audit log: every change made from interzone to a server (accounts,
// rooms, media, reports, tokens, installs and the other playbook runs),
// when, by which route and whether it worked, kept on this computer.
// Reading isn't logged, and neither are passwords.

// AuditEntry is one change.
type AuditEntry struct {
	At      time.Time
	Server  string // the interzone server (profile) it was made to
	Domain  string
	Account string `json:",omitempty"` // the admin account it was made as
	Via     string // "admin API", "playbook over SSH", "admin room", "MAS" or "playbook"
	What    string
	Err     string `json:",omitempty"`
}

var auditMu sync.Mutex

// AuditFile is where the log is kept, a JSON line a change.
func AuditFile() string { return filepath.Join(config.DataDir(), "audit.jsonl") }

// audit notes a change; what "" is a read, left out.
func audit(c *config.Config, account, via, what string, err error) {
	if what == "" {
		return
	}
	e := AuditEntry{At: time.Now().UTC(), Server: config.Active(), Domain: c.Domain, Account: account, Via: via, What: what}
	if err != nil {
		e.Err = err.Error()
		slog.Error("change failed", "what", what, "via", via, "account", account, "err", err)
	} else {
		slog.Info("changed", "what", what, "via", via, "account", account)
	}
	b, _ := json.Marshal(e)
	auditMu.Lock()
	defer auditMu.Unlock()
	_ = os.MkdirAll(filepath.Dir(AuditFile()), 0o700)
	// shortcut: the file only grows, a few hundred bytes a change; trim it if it ever matters.
	f, ferr := os.OpenFile(AuditFile(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if ferr != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

// ReadAudit is the log's changes to server, newest first.
func ReadAudit(server string) ([]AuditEntry, error) {
	f, err := os.Open(AuditFile())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []AuditEntry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var e AuditEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.Server == server {
			out = append(out, e)
		}
	}
	slices.Reverse(out)
	return out, sc.Err()
}

// auditPaths say what admin API calls do, by method and path; IDs come
// from the path's groups, unescaped. Others are logged by method and path.
var auditPaths = []struct {
	method string
	re     *regexp.Regexp
	what   string
}{
	{"DELETE", regexp.MustCompile(`^/_synapse/admin/v1/event_reports/(\d+)$`), "dismissed report %s"},
	{"POST", regexp.MustCompile(`^/_synapse/admin/v1/user/([^/]+)/redact$`), "deleted %s's messages"},
	{"POST", regexp.MustCompile(`^/_synapse/admin/v1/send_server_notice$`), "sent a server notice"},
	{"DELETE", regexp.MustCompile(`^/_synapse/admin/v2/rooms/([^/]+)$`), "deleted the room %s"},
	{"POST", regexp.MustCompile(`^/_synapse/admin/v1/purge_history/([^/]+)`), "deleted old history in %s"},
	{"POST", regexp.MustCompile(`^/_synapse/admin/v1/federation/destinations/([^/]+)/reset_connection$`), "retried sending to %s"},
	{"POST", regexp.MustCompile(`^/_synapse/admin/v1/media/[^/]+/delete`), "deleted old uploads"},
	{"POST", regexp.MustCompile(`^/_synapse/admin/v1/purge_media_cache`), "cleared cached copies of other servers' files"},
	{"POST", regexp.MustCompile(`^/_synapse/admin/v1/user/([^/]+)/media/quarantine$`), "quarantined %s's files"},
}

// auditWhat says what an admin request changes, "" for a read.
func auditWhat(req map[string]any) string {
	if what, ok := req["audit"].(string); ok { // said by the caller, who knows more
		return what
	}
	user, _ := req["user"].(string)
	switch req["op"] {
	case "logout_all":
		return "signed out every session of " + user
	case "update":
		body, _ := req["body"].(map[string]any)
		return userChange(user, body)
	case "delete_user_media":
		return "deleted the files " + user + " uploaded"
	case "call":
		method, _ := req["method"].(string)
		path, _ := req["path"].(string)
		body, _ := req["body"].(map[string]any)
		return callWhat(method, path, body)
	case "calls":
		calls, _ := req["calls"].([]map[string]any)
		var parts []string
		for _, call := range calls {
			method, _ := call["method"].(string)
			path, _ := call["path"].(string)
			body, _ := call["body"].(map[string]any)
			if w := callWhat(method, path, body); w != "" {
				parts = append(parts, w)
			}
		}
		return strings.Join(parts, "; ")
	}
	return "" // list, rooms, federation, media, reports, db: reads
}

func callWhat(method, path string, body map[string]any) string {
	if method == "GET" || method == "" {
		return ""
	}
	path, _, _ = strings.Cut(path, "?")
	if u, ok := strings.CutPrefix(path, "/_synapse/admin/v2/users/"); ok && method == "PUT" && !strings.Contains(u, "/") {
		u, _ = url.PathUnescape(u)
		return userChange(u, body)
	}
	if id, ok := strings.CutSuffix(strings.TrimPrefix(path, "/_synapse/admin/v1/rooms/"), "/block"); ok && method == "PUT" {
		id, _ = url.PathUnescape(id)
		if b, _ := body["block"].(bool); b {
			return "blocked the room " + id
		}
		return "unblocked the room " + id
	}
	for _, p := range auditPaths {
		if m := p.re.FindStringSubmatch(path); m != nil && p.method == method {
			if len(m) > 1 {
				id, _ := url.PathUnescape(m[1])
				return fmt.Sprintf(p.what, id)
			}
			return p.what
		}
	}
	unescaped, _ := url.PathUnescape(path)
	return method + " " + unescaped
}

// userChange says what a change to an account does, without its password.
func userChange(user string, body map[string]any) string {
	var parts []string
	keys := make([]string, 0, len(body))
	for k := range body {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		on, _ := body[k].(bool)
		switch k {
		case "password":
			parts = append(parts, "set a new password")
		case "admin":
			parts = append(parts, map[bool]string{true: "made an admin", false: "no longer an admin"}[on])
		case "deactivated":
			parts = append(parts, map[bool]string{true: "deactivated", false: "reactivated"}[on])
		case "logout_devices":
		default:
			parts = append(parts, "changed "+k)
		}
	}
	if len(parts) == 0 {
		return "changed " + user
	}
	return user + ": " + strings.Join(parts, ", ")
}

// actionWhat says what a run changes, "" for one that only reads.
func actionWhat(c *config.Config, o Options) string {
	switch o.Action {
	case ActionInstall:
		return "installed the configuration (install or update)"
	case ActionRestart:
		return "restarted the services"
	case ActionRegister:
		return "created the account " + o.User.Name + map[bool]string{true: ", an admin", false: ""}[o.User.Admin]
	case ActionBackup:
		return "backed up the database"
	case ActionRollback:
		return "rolled back to an earlier install"
	case ActionRestore:
		return "restored a backup"
	case ActionSchedule:
		return "set the backup schedule"
	case ActionMigrate:
		return "moved the server to " + o.NewTarget.Host
	case ActionTags:
		return "ran " + cmpOr(o.Title, "the playbook tags "+o.Tags)
	case ActionUninstall:
		return "uninstalled everything"
	case ActionAlerts:
		return "set up the alerts"
	case ActionBulkUsers:
		return fmt.Sprintf("created %d accounts", len(o.Users))
	case ActionHost:
		return "set up hosting of the swarm's files"
	case ActionBuddyFetch:
		return "brought back the newest backup from the backup buddy"
	}
	return "" // checks, backup tests, logs, images, disk, dry runs, bundles, fetching backups, self-update: nothing on the server changes
}
