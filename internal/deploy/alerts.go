package deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"interzone/internal/catalog"
	"interzone/internal/config"
)

// The server checks itself on a timer, as scheduled backups do, so alerts
// come even when this computer is off: failed matrix-* services, the
// homeserver not answering, a certificate close to expiring, a disk
// nearly full. It sends a message when the set of problems changes, so a
// problem is told once and so is its end.

const alertsScript = `#!/bin/bash
# Written by interzone: checks this Matrix server and sends a message when
# what's wrong changes. "interzone-alerts test" sends a test message.
set -uo pipefail
set -a; . "${IZ_ENV:-/etc/interzone-alerts.env}"; set +a
state=${IZ_STATE:-/var/lib/interzone-alerts.state}

# A Matrix message: the headline coloured by what it says, the lines after
# it as a list (★ ones in bold), and where and when it came from.
send_matrix() {
  python3 - "$1" <<'PY'
import html, json, os, ssl, sys, time, urllib.parse, urllib.request
msg = sys.argv[1]
head, *rest = msg.split("\n")
color = {"✗": "#e5484d", "✓": "#30a46c"}.get(head[:1], "#8e4ec6")
out = ['<h4><font data-mx-color="%s" color="%s">%s</font></h4>' % (color, color, html.escape(head))]
items = []
for line in rest:
    if line[:2] in ("• ", "★ "):
        text = html.escape(line[2:])
        items.append("<li><b>★ %s</b></li>" % text if line[0] == "★" else "<li>%s</li>" % text)
    elif line.strip():
        out.append("<p>%s</p>" % html.escape(line))
if items:
    out.append("<ul>%s</ul>" % "".join(items))
out.append("<p><sub>interzone · %s · %s</sub></p>" % (html.escape(os.environ["IZ_HOST"]), time.strftime("%Y-%m-%d %H:%M %Z")))
ctx = ssl._create_unverified_context() if os.environ.get("IZ_MATRIX_INSECURE") == "true" else None
def call(method, path, body):
    req = urllib.request.Request(os.environ["IZ_MATRIX_HS"].rstrip("/") + path, json.dumps(body).encode(), method=method,
        headers={"Authorization": "Bearer " + os.environ["IZ_MATRIX_TOKEN"], "Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=20, context=ctx) as resp:
        return json.load(resp)
# Joining is how an alias becomes a room ID; in a room already, it changes nothing.
room = call("POST", "/_matrix/client/v3/join/" + urllib.parse.quote(os.environ["IZ_MATRIX_ROOM"], safe=""), {})["room_id"]
call("PUT", "/_matrix/client/v3/rooms/%s/send/m.room.message/interzone%d" % (urllib.parse.quote(room, safe=""), time.time_ns()),
    {"msgtype": "m.text", "body": msg, "format": "org.matrix.custom.html", "formatted_body": "".join(out)})
PY
}

send() {
  if [ "${IZ_MATRIX:-}" = true ]; then
    send_matrix "$1"
  elif [ "$IZ_JSON" = true ]; then
    printf '%s' "$1" | python3 -c 'import json, sys; m = sys.stdin.read(); print(json.dumps({"text": m, "body": m, "content": m}))' |
      curl -fsS -m 20 -o /dev/null -H 'Content-Type: application/json' --data-binary @- "$IZ_URL"
  else
    curl -fsS -m 20 -o /dev/null -H "Title: Matrix $IZ_DOMAIN" --data-binary "$1" "$IZ_URL"
  fi
}

if [ "${1:-}" = test ]; then
  send "interzone alerts are on for $IZ_DOMAIN: you'll hear here when something breaks, and when it's fixed."
  exit
fi

problems=()
while read -r unit _; do
  problems+=("$unit has failed")
done < <(systemctl list-units 'matrix-*.service' --state=failed --no-legend --plain 2>/dev/null)
if ! curl -ksS -m 15 -o /dev/null -f --resolve "$IZ_HOST:$IZ_PORT:127.0.0.1" "$IZ_SCHEME://$IZ_HOST:$IZ_PORT/_matrix/client/versions" 2>/dev/null; then
  problems+=("$IZ_SCHEME://$IZ_HOST doesn't answer")
fi
if [ "$IZ_SCHEME" = https ] && command -v openssl >/dev/null; then
  for h in ${IZ_CERT_HOSTS:-$IZ_HOST}; do
    if ! openssl s_client -connect 127.0.0.1:443 -servername "$h" </dev/null 2>/dev/null | openssl x509 -noout -checkend 1209600 >/dev/null 2>&1; then
      problems+=("the certificate of $h expires within 14 days, or can't be read")
    fi
  done
fi
while read -r use mount; do
  if [ "${use%?}" -ge 90 ]; then
    problems+=("$mount is $use full")
  fi
done < <(df -P / /matrix 2>/dev/null | awk 'NR > 1 && !seen[$6]++ { print $5, $6 }')
# Mirrors only have to answer: a registry says 401, a repository root 403.
for m in ${IZ_MIRRORS:-}; do
  code=$(curl -sS -m 20 -o /dev/null -r 0-0 -w '%{http_code}' "$m" 2>/dev/null)
  if [ "${code:-000}" -lt 200 ] || [ "$code" -ge 500 ]; then
    problems+=("the mirror $m doesn't answer")
  fi
done

# Once a day, the playbook's changelog: entries newer than the titles in
# $news are sent, those about this server's components first.
news=${IZ_NEWS:-/var/lib/interzone-alerts.news}
if [ -n "${IZ_PLAYBOOK:-}" ] && [ -s "$news" ] && [ -z "$(find "$news" -mmin -1380 2>/dev/null)" ]; then
  tmp=$(mktemp -d)
  if git clone -q --depth 1 --filter=blob:none --no-checkout "$IZ_PLAYBOOK" "$tmp/p" 2>/dev/null &&
    git -C "$tmp/p" show HEAD:CHANGELOG.md > "$tmp/CHANGELOG.md" 2>/dev/null; then
    msg=$(python3 - "$news" "$tmp/CHANGELOG.md" <<'PY'
import os, re, sys
seen = set(l.strip() for l in open(sys.argv[1]))
hs = os.environ.get("IZ_HOMESERVER", "").lower()
words = [w for w in os.environ.get("IZ_WATCH", "").lower().split("|") if w]
new = []
for l in open(sys.argv[2]):
    if l.startswith("## "):
        if l[3:].strip() in seen:
            break
        new.append([l[3:].strip(), ""])
    elif new:
        new[-1][1] += l.lower()
# by title for the homeserver: nearly every entry mentions Synapse in passing
yours = lambda t, b: bool(hs and hs in t.lower()) or any(w in b or w in t.lower() for w in words)
new.sort(key=lambda n: not yours(*n))
if new:
    print("%d new in the Matrix playbook's changelog (interzone's Updates shows them):" % len(new))
for t, b in new:
    print(("★ " if yours(t, b) else "• ") + re.sub(r"\[([^]]*)\]\([^)]*\)", r"\1", t))
PY
)
    if [ -z "$msg" ] || send "$msg"; then
      sed -n 's/^## //p' "$tmp/CHANGELOG.md" > "$news"
    fi
  fi
  rm -rf "$tmp"
fi

# Traffic, from Synapse's units in journald (its access log when on, else
# nginx's): a user, address or server making far more requests than it
# usually does, and other servers falling silent. Each run's counts go
# into a slow moving average per sender, in $tstate.
tstate=${IZ_TSTATE:-/var/lib/interzone-alerts.traffic}
if [ "${IZ_TRAFFIC:-false}" = true ]; then
  while IFS= read -r p; do
    [ -n "$p" ] && problems+=("$p")
  done < <(python3 - "$tstate" <<'PY'
import json, re, subprocess, sys, time
path = sys.argv[1]
try:
    st = json.load(open(path))
except Exception:
    st = {}
now = time.time()
args = ["journalctl", "-q", "-u", "matrix-synapse*", "-o", "short-unix", "--show-cursor"]
args += ["--after-cursor=" + st["cursor"]] if st.get("cursor") else ["--since=-5min"]
out = subprocess.run(args, capture_output=True, text=True).stdout
exact_re = re.compile(r"synapse\.access\.http\.\d+ - \d+ - INFO - \S+ - (\S+) - \d+ - \{([^}]*)\} Processed request")
nginx_re = re.compile(r'^(\S+) - \S+ \[[^\]]*\] "\S+ (\S+)[^"]*" \d+ \d+ "[^"]*" "[^"]*" "([^"]*)"')
exact, nginx = [], []
for line in out.splitlines():
    if line.startswith("-- cursor: "):
        st["cursor"] = line[11:]
        continue
    msg = line.split(": ", 1)[-1]
    m = exact_re.search(msg)
    if m:
        who = m.group(2).split(" ")[0]
        if who and who != "None":
            exact.append((who, not who.startswith("@")))
        continue
    m = nginx_re.search(msg)
    if m:
        addr = m.group(3).split(",")[0].strip()
        addr = addr if addr not in ("", "-") else m.group(1)
        path = m.group(2)
        fed = path.startswith("/_matrix/federation/") or path.startswith("/_matrix/key/")
        if fed or path.startswith("/_matrix/client/") or path.startswith("/_matrix/media/"):
            nginx.append(("the address " + addr.replace("::ffff:", ""), fed))
hits = exact or nginx
counts, fed = {}, 0
for who, f in hits:
    key = ("the server " + who if exact else who) if f else who
    counts[key] = counts.get(key, 0) + 1
    fed += f
tot = st.setdefault("total", {"since": now, "people": 0, "servers": 0})
tot["servers"] += fed
tot["people"] += len(hits) - fed
first = "at" not in st
mins = max(1.0, (now - st.get("at", now)) / 60)
st["at"] = now
ew, flagged = st.setdefault("ewma", {}), set(st.get("flagged", []))
keep = 1 - (1 - 0.005) ** mins  # half of it changes in about 2 hours
problems = []
for key in set(ew) | set(counts):
    rate, usual = counts.get(key, 0) / mins, ew.get(key, 0.0)
    loud = rate >= 60 and rate >= 10 * max(usual, 1) or key in flagged and rate >= 30
    if loud and not first:
        flagged.add(key)
        problems.append("unusually many requests from " + key)
        continue
    flagged.discard(key)
    ew[key] = usual + (rate - usual) * keep
    if ew[key] < 0.02:
        del ew[key]
if len(ew) > 3000:
    st["ewma"] = dict(sorted(ew.items(), key=lambda kv: -kv[1])[:3000])
st["flagged"] = sorted(flagged)
fed_rate, fed_usual = fed / mins, st.get("fed", 0.0)
if fed_rate > 0 or fed_usual < 2:
    st.pop("quiet_since", None)
else:
    st.setdefault("quiet_since", now - mins * 60)
if not first and now - st.get("quiet_since", now) >= 15 * 60:
    problems.append("no requests from other servers for 15 minutes or more: federation may be blocked or cut off")
if "quiet_since" not in st:
    st["fed"] = fed_usual + (fed_rate - fed_usual) * keep
json.dump(st, open(path + ".new", "w"))
import os
os.replace(path + ".new", path)
for p in sorted(problems)[:10]:
    print(p)
PY
)
fi

# Abuse, from Synapse's database over the last hour: a burst of new
# accounts, someone here inviting crowds, a room flooded with joins. Each
# is worded without its count, so it's told once while it lasts.
abuse=
if [ "${IZ_ABUSE:-false}" = true ]; then
  while IFS= read -r p; do
    [ -n "$p" ] && problems+=("$p") && abuse=1
  done < <(docker exec -i --env-file=/matrix/postgres/env-postgres-psql matrix-postgres psql -h matrix-postgres -d synapse -At -v dom="$IZ_DOMAIN" 2>/dev/null <<'SQL'
SELECT 'a burst of new accounts: far more signed up in the last hour than usual' FROM (
  SELECT (SELECT count(*) FROM users WHERE creation_ts > extract(epoch FROM now()) - 3600 AND appservice_id IS NULL) AS n,
    (SELECT count(*) / 720.0 FROM users WHERE creation_ts > extract(epoch FROM now()) - 30 * 86400 AND appservice_id IS NULL) AS usual) s
  WHERE n >= 10 AND n >= 5 * usual
UNION ALL
SELECT rm.sender || ' invited 20 or more people in the last hour' FROM room_memberships rm JOIN events e USING (event_id)
  WHERE rm.membership = 'invite' AND e.origin_server_ts > (extract(epoch FROM now()) - 3600) * 1000 AND rm.sender LIKE '%:' || :'dom'
  GROUP BY rm.sender HAVING count(DISTINCT rm.user_id) >= 20
UNION ALL
SELECT rm.user_id || ' joined 15 or more rooms in the last hour' FROM room_memberships rm JOIN events e USING (event_id)
  WHERE rm.membership = 'join' AND e.origin_server_ts > (extract(epoch FROM now()) - 3600) * 1000 AND rm.user_id LIKE '%:' || :'dom'
  GROUP BY rm.user_id HAVING count(DISTINCT rm.room_id) >= 15
UNION ALL
SELECT 'a flood of joins into ' || left(regexp_replace(coalesce(max(s.name), rm.room_id), '[[:cntrl:]]', ' ', 'g'), 60) || ': 50 or more in the last hour'
  FROM room_memberships rm JOIN events e USING (event_id) LEFT JOIN room_stats_state s USING (room_id)
  WHERE rm.membership = 'join' AND e.origin_server_ts > (extract(epoch FROM now()) - 3600) * 1000
  GROUP BY rm.room_id HAVING count(*) >= 50;
SQL
)
fi

# A report every day or week, the figures beside the last report's.
rstate=${IZ_RSTATE:-/var/lib/interzone-alerts.report}
case "${IZ_REPORT:-off}" in daily) every=1380 ;; weekly) every=10020 ;; *) every= ;; esac
if [ -n "$every" ] && [ -z "$(find "$rstate" -mmin -"$every" 2>/dev/null)" ]; then
  figures=$(docker exec --env-file=/matrix/postgres/env-postgres-psql matrix-postgres psql -h matrix-postgres -d synapse -AtF '|' -c "
    SELECT (SELECT count(*) FROM users WHERE deactivated = 0 AND is_guest = 0 AND appservice_id IS NULL),
      (SELECT count(DISTINCT user_id) FROM user_ips WHERE last_seen > (extract(epoch FROM now()) - $every * 60) * 1000),
      (SELECT count(*) FROM users WHERE creation_ts > extract(epoch FROM now()) - $every * 60 AND appservice_id IS NULL),
      (SELECT count(*) FROM rooms), (SELECT count(*) FROM destinations),
      (SELECT count(*) FROM destinations WHERE failure_ts IS NOT NULL), pg_database_size(current_database()),
      (SELECT coalesce(sum(media_length), 0) FROM local_media_repository),
      (SELECT coalesce(sum(media_length), 0) FROM remote_media_cache)" 2>/dev/null)
  disk=$(df -P / /matrix 2>/dev/null | awk 'NR > 1 && !seen[$6]++ { print $6 "=" $5 }' | tr '\n' ' ')
  backup=$(ls -1t "${IZ_BACKUPS:-/matrix/interzone-backups}"/*.sql.gz 2>/dev/null | head -1)
  msg=$(python3 - "$rstate" "$tstate" "$every" "$figures" "$disk" "$backup" <<'PY'
import json, os, sys, time
path, tpath, every, figures, disk, backup = sys.argv[1:7]
try:
    last = json.load(open(path))
except Exception:
    last = None
now = {}
names = ["people", "active", "new", "rooms", "servers", "failing", "db", "media", "cached"]
parts = figures.strip().split("|")
if len(parts) == len(names):
    now = dict(zip(names, map(int, parts)))
now["disk"] = {d.split("=")[0]: int(d.split("=")[1].rstrip("%")) for d in disk.split() if "=" in d}
try:
    t = json.load(open(tpath))
    tot = t.get("total") or {}
    now["requests"] = [tot.get("people", 0), tot.get("servers", 0)]
    t["total"] = {"since": time.time(), "people": 0, "servers": 0}
    json.dump(t, open(tpath, "w"))
except Exception:
    pass
def size(n):
    for unit in ("B", "KB", "MB", "GB", "TB"):
        if abs(n) < 1000 or unit == "TB":
            return ("%.0f %s" if unit == "B" else "%.1f %s") % (n, unit)
        n /= 1000
def change(key, fmt=str):
    if not last or key not in last or key not in now or now[key] == last[key]:
        return ""
    d = now[key] - last[key]
    return " (%s%s)" % ("+" if d > 0 else "-", fmt(abs(d)))
def count(n):
    return "%.1fM" % (n / 1e6) if n >= 1e6 else "%.1fk" % (n / 1e3) if n >= 1e4 else str(n)
lines = []
if "people" in now:
    lines.append("• People: %d accounts%s, %d active, %d new" % (now["people"], change("people"), now["active"], now["new"]))
    lines.append("• Rooms: %d%s" % (now["rooms"], change("rooms")))
    lines.append("• Federation: %d servers, %d failing" % (now["servers"], now["failing"]))
if "requests" in now:
    lines.append("• Requests: %s from people, %s from other servers" % (count(now["requests"][0]), count(now["requests"][1])))
if "db" in now:
    lines.append("• Database %s%s · media %s uploaded here, %s cached" % (size(now["db"]), change("db", size), size(now["media"]), size(now["cached"])))
for mount, use in sorted(now["disk"].items()):
    was = (last or {}).get("disk", {}).get(mount)
    lines.append("• Disk %s: %d%% full%s" % (mount, use, " (%+d points)" % (use - was) if was is not None and was != use else ""))
if backup:
    days = (time.time() - os.path.getmtime(backup)) / 86400
    lines.append(("★ " if days > 2 else "• ") + "Last backup: %s" % ("today" if days < 1 else "%d days ago" % days))
else:
    lines.append("• No database backups on the server (Backups schedules them)")
json.dump(now, open(path + ".new", "w"))
if last is not None:  # the first run only takes the figures to compare with
    print(("Weekly" if int(every) > 2000 else "Daily") + " report for " + os.environ["IZ_DOMAIN"])
    print("\n".join(lines))
PY
)
  if [ -z "$msg" ] || send "$msg"; then
    mv -f "$rstate.new" "$rstate" 2>/dev/null
  fi
fi

now=$(printf '%s\n' "${problems[@]+"${problems[@]}"}")
before=$(cat "$state" 2>/dev/null || true)
[ "$now" = "$before" ] && exit 0
if [ -z "$now" ]; then
  send "✓ $IZ_DOMAIN: everything is fine again." || exit 1
else
  msg="✗ $IZ_DOMAIN:"
  for p in "${problems[@]}"; do msg+=$'\n'"• $p"; done
  if [ -n "$abuse" ]; then
    msg+=$'\n'"In interzone: Users, f to \"new in a day\", then X deactivates them; x on Sign-up tokens revokes a token."
  fi
  send "$msg" || exit 1
fi
printf '%s' "$now" > "$state"
`

const alertsPlay = `- name: Set up alerts
  hosts: matrix_servers
  become: true
  gather_facts: false
  tasks:
    - name: Check the schedule
      ansible.builtin.command:
        argv: [systemd-analyze, calendar, "{{ interzone_every }}"]
      changed_when: false
      when: interzone_enabled | bool

    - name: Install curl, openssl, git and python3
      ansible.builtin.package:
        name: [curl, openssl, git, python3]
        state: present
      when: interzone_enabled | bool

    - name: Write the settings
      ansible.builtin.copy:
        dest: /etc/interzone-alerts.env
        mode: "0600"
        content: |
          IZ_DOMAIN={{ interzone_domain | quote }}
          IZ_HOST={{ interzone_host | quote }}
          IZ_CERT_HOSTS={{ interzone_cert_hosts | join(' ') | quote }}
          IZ_SCHEME={{ interzone_scheme | quote }}
          IZ_PORT={{ interzone_port | quote }}
          IZ_URL={{ interzone_url | quote }}
          IZ_JSON={{ interzone_json | bool | lower }}
          IZ_MATRIX={{ interzone_matrix | bool | lower }}
          IZ_MATRIX_HS={{ interzone_matrix_hs | quote }}
          IZ_MATRIX_ROOM={{ interzone_matrix_room | quote }}
          IZ_MATRIX_TOKEN={{ interzone_matrix_token | quote }}
          IZ_MATRIX_INSECURE={{ interzone_matrix_insecure | bool | lower }}
          IZ_MIRRORS={{ interzone_mirrors | join(' ') | quote }}
          IZ_PLAYBOOK={{ interzone_playbook | quote }}
          IZ_HOMESERVER={{ interzone_homeserver | quote }}
          IZ_WATCH={{ interzone_watch | join('|') | quote }}
          IZ_TRAFFIC={{ interzone_traffic | bool | lower }}
          IZ_ABUSE={{ interzone_abuse | bool | lower }}
          IZ_REPORT={{ interzone_report | quote }}
          IZ_BACKUPS={{ interzone_backups | quote }}
      no_log: true
      when: interzone_enabled | bool

    - name: Note the changelog entries already known
      ansible.builtin.copy:
        dest: /var/lib/interzone-alerts.news
        content: "{{ interzone_seen }}"
        force: false
        mode: "0644"
      when: interzone_enabled | bool and interzone_seen != ""

    - name: Install the check
      ansible.builtin.copy:
        dest: /usr/local/bin/interzone-alerts
        mode: "0755"
        content: "{{ interzone_script }}"
      when: interzone_enabled | bool

    - name: Install the service and timer
      ansible.builtin.copy:
        dest: "/etc/systemd/system/{{ item.name }}"
        mode: "0644"
        content: "{{ item.content }}"
      loop:
        - name: interzone-alerts.service
          content: |
            [Unit]
            Description=Check the Matrix server and send alerts (interzone)

            [Service]
            Type=oneshot
            ExecStart=/usr/local/bin/interzone-alerts
        - name: interzone-alerts.timer
          content: |
            [Unit]
            Description=Check the Matrix server (interzone)

            [Timer]
            OnCalendar={{ interzone_every }}
            Persistent=true

            [Install]
            WantedBy=timers.target
      loop_control:
        label: "{{ item.name }}"
      when: interzone_enabled | bool

    - name: Send a test message
      ansible.builtin.command: /usr/local/bin/interzone-alerts test
      changed_when: false
      when: interzone_enabled | bool

    - name: Start the timer
      ansible.builtin.systemd:
        name: interzone-alerts.timer
        enabled: true
        state: restarted
        daemon_reload: true
      when: interzone_enabled | bool

    - name: Stop the timer
      ansible.builtin.systemd:
        name: interzone-alerts.timer
        enabled: false
        state: stopped
      failed_when: false
      when: not interzone_enabled | bool

    - name: Remove the timer, service and check
      ansible.builtin.file:
        path: "{{ item }}"
        state: absent
      loop:
        - /etc/systemd/system/interzone-alerts.timer
        - /etc/systemd/system/interzone-alerts.service
        - /usr/local/bin/interzone-alerts
        - /etc/interzone-alerts.env
        - /var/lib/interzone-alerts.state
        - /var/lib/interzone-alerts.news
        - /var/lib/interzone-alerts.traffic
        - /var/lib/interzone-alerts.report
      when: not interzone_enabled | bool
`

// alertMirrors are the mirrors the server installs and updates from.
func alertMirrors(c *config.Config) []string {
	s := c.Sources
	var out []string
	if s.UseRegistry && s.RegistryPrefix != "" {
		host, _, _ := strings.Cut(s.RegistryPrefix, "/")
		out = append(out, "https://"+host+"/v2/")
	}
	for _, u := range []string{s.APTMirror, s.DockerPackageURL, s.PlaybookGit, s.RolesGitBase} {
		if u != "" && !slices.Contains(out, u) {
			out = append(out, u)
		}
	}
	return out
}

// watchWords tie a changelog entry to this server, as markYours does:
// the doc pages of enabled components and the words in mentions.
func watchWords(c *config.Config) []string {
	var out []string
	for _, comp := range catalog.Components {
		if c.Enabled(comp) {
			if comp.Doc != "" {
				out = append(out, strings.ToLower(comp.Doc))
			}
			out = append(out, mentions[comp.ID]...)
		}
	}
	return out
}

func hsName(id string) string {
	for _, h := range catalog.Homeservers {
		if h.ID == id {
			return h.Name
		}
	}
	return ""
}

// seenTitles are the entries of the local playbook's changelog, which the
// server starts from so only later ones are sent.
func seenTitles(c *config.Config) string {
	b, _ := os.ReadFile(filepath.Join(c.PlaybookDir, "CHANGELOG.md"))
	var out strings.Builder
	for _, l := range strings.Split(string(b), "\n") {
		if t, ok := strings.CutPrefix(l, "## "); ok {
			out.WriteString(strings.TrimSpace(t) + "\n")
		}
	}
	return out.String()
}

// AlertsProblem says what's wrong with where alerts go, or "".
func AlertsProblem(a config.Alerts) string {
	web := func(u string) bool {
		p, err := url.Parse(u)
		return err == nil && (p.Scheme == "https" || p.Scheme == "http") && p.Host != ""
	}
	switch {
	case !a.Matrix && !web(a.URL):
		return "The alerts address must be an http(s):// URL, e.g. https://ntfy.sh/a-long-random-topic."
	case !a.Matrix:
		return ""
	case !web(a.Homeserver):
		return "The homeserver must be an http(s):// URL, e.g. https://matrix.example.org."
	case !strings.Contains(a.Room, ":") || (a.Room[0] != '!' && a.Room[0] != '#'):
		return "The room is its ID (!abc…:example.org) or an address (#alerts:example.org)."
	case strings.TrimSpace(a.Token) == "":
		return "The access token of the account that posts the alerts is missing."
	}
	return ""
}

func (r *Runner) alerts(ctx context.Context) error {
	r.begin(StepAlerts)
	a := r.cfg.Alerts
	if a.Enabled {
		if !calendarSafe.MatchString(a.Every) {
			return fmt.Errorf("%q isn't a schedule systemd understands (try *:0/5 for every 5 minutes)", a.Every)
		}
		if p := AlertsProblem(a); p != "" {
			return fmt.Errorf("%s", p)
		}
	}
	scheme, port := "https", "443"
	if r.cfg.SSL.Mode == "none" {
		scheme, port = "http", "80"
	}
	// A self-signed certificate is only trusted on this server's own name.
	insecure := r.cfg.SSL.Mode == "selfsigned" && strings.Contains(a.Homeserver, "//"+r.cfg.ClientHost())
	// The URL may hold a secret topic or token, so it goes in a file, not
	// on the command line.
	vars, _ := json.Marshal(map[string]any{"interzone_enabled": a.Enabled, "interzone_every": a.Every,
		"interzone_matrix": a.Matrix, "interzone_matrix_hs": a.Homeserver, "interzone_matrix_room": a.Room,
		"interzone_matrix_token": a.Token, "interzone_matrix_insecure": insecure,
		"interzone_url": a.URL, "interzone_json": a.JSON, "interzone_domain": r.cfg.Domain,
		"interzone_host": r.cfg.ClientHost(), "interzone_cert_hosts": r.cfg.DNSRecords(), "interzone_scheme": scheme, "interzone_port": port,
		"interzone_script": alertsScript, "interzone_mirrors": alertMirrors(r.cfg),
		"interzone_playbook": r.cfg.Sources.PlaybookGit, "interzone_homeserver": hsName(r.cfg.Homeserver),
		"interzone_watch": watchWords(r.cfg), "interzone_seen": seenTitles(r.cfg),
		"interzone_traffic": !a.NoTraffic && r.cfg.Homeserver == "synapse",
		"interzone_abuse":   !a.NoAbuse && r.cfg.Homeserver == "synapse", "interzone_report": a.ReportEvery(),
		"interzone_backups": ServerBackupDir})
	dir := filepath.Join(r.cfg.PlaybookDir, "inventory")
	varsFile := filepath.Join(dir, "interzone-alerts-vars.json")
	if err := os.WriteFile(varsFile, vars, 0o600); err != nil {
		return err
	}
	defer os.Remove(varsFile)
	play := filepath.Join(dir, "interzone-alerts.yml")
	if err := os.WriteFile(play, []byte(alertsPlay), 0o644); err != nil {
		return err
	}
	return r.exec(ctx, StepAlerts, r.cfg.PlaybookDir, "ansible-playbook", "-i", "inventory/hosts", play, "-e", "@"+varsFile)
}
