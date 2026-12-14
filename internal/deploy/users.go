package deploy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"math/rand/v2"
	"strings"
	"sync"
	"time"

	"interzone/internal/config"
	"interzone/internal/logx"
)

// User admin talks to Synapse's admin API from inside the matrix-synapse
// container, so it needs neither the admin API exposed publicly nor DNS
// and certificates working from this computer. The request (with the admin
// password) travels in an owner-only file, never on a command line.

// MatrixUser is an account as Synapse's admin API lists it.
type MatrixUser struct {
	ID          string
	DisplayName string
	Admin       bool
	Deactivated bool
	Created     time.Time
	LastSeen    time.Time

	// Bridge is the appservice the account belongs to (a bridge's puppet
	// or bot), "" for a person. Bot marks the appservice's own account.
	Bridge string
	Bot    bool
	// Rooms and Devices are -1 when they weren't counted (an appservice
	// account, or more people than are worth asking about).
	Rooms, Devices int
	MediaCount     int
	MediaBytes     int64
	Emails         []string // and phone numbers
	Type           string   // Synapse's user_type: "", "bot" or "support"
	Locked         bool
	ShadowBanned   bool
	Avatar         bool
}

// Person reports whether the account is someone's, not a bridge's.
func (u MatrixUser) Person() bool { return u.Bridge == "" }

// UserList is everyone on the server, with a few totals.
type UserList struct {
	Users []MatrixUser
	Rooms int // rooms the server knows of, -1 if it didn't say
}

// AdminLogin is the account interzone signs in as to administer users.
type AdminLogin struct {
	User     string
	Password string
	// Token is the session's access token, reused between calls so
	// Synapse's login rate limit isn't hit. Set by every call.
	Token string
	// Via forces the route: "api" (the public admin API only) or "ssh"
	// (a play on the server only); "" tries the API, then SSH.
	Via  string
	used string // the route the last call took, for the audit log
}

// AdminVia is the route tab's admin calls take: "api" or "ssh".
func AdminVia(c *config.Config, tab string) string {
	if v := c.AdminVia[tab]; v != "" {
		return v
	}
	if c.APIOnly || c.APIToken != "" && AdminAPIOpen(c) {
		return "api"
	}
	return "ssh"
}

// AdminViaChoice is whether a tab can switch between the two: Synapse
// deployed by interzone, so both its admin API and SSH are there.
func AdminViaChoice(c *config.Config) bool {
	return c.Homeserver == "synapse" && !c.APIOnly
}

// ErrAdminLogin means the admin username or password was refused.
type ErrAdminLogin struct{ Msg string }

func (e ErrAdminLogin) Error() string { return "the admin login was refused: " + e.Msg }

const adminScript = `
import json, sys, urllib.request, urllib.parse, urllib.error
req = json.load(sys.stdin)
# In the Synapse container, or on the admin's computer through the public
# admin API (base given), with the database's parts fetched before.
base = req.get("base") or "http://127.0.0.1:8008"
class Failed(Exception):
    pass
tls = None
if req.get("insecure"):
    import ssl
    tls = ssl._create_unverified_context()
def call(method, path, body=None, token=None):
    data = None if body is None else json.dumps(body).encode()
    r = urllib.request.Request(base + path, data=data, method=method, headers={"Content-Type": "application/json", "User-Agent": "interzone"})
    if token:
        r.add_header("Authorization", "Bearer " + token)
    try:
        with urllib.request.urlopen(r, timeout=60, context=tls) as resp:
            return json.load(resp)
    except urllib.error.HTTPError as e:
        try:
            err = json.load(e)
        except Exception:
            err = {}
            if req.get("base") and e.code in (404, 502, 503, 504):
                # Not Synapse answering: the admin API isn't exposed (yet).
                raise Failed({"error": "the admin API doesn't answer at " + base, "errcode": "IZ_UNREACHABLE", "path": path.split("?")[0]})
        raise Failed({"error": err.get("error") or ("HTTP %d" % e.code), "errcode": err.get("errcode", ""), "path": path.split("?")[0]})
    except (urllib.error.URLError, OSError) as e:
        if not req.get("base"):
            raise
        raise Failed({"error": "the admin API doesn't answer at %s: %s" % (base, getattr(e, "reason", e)), "errcode": "IZ_UNREACHABLE", "path": path.split("?")[0]})
def part(name, fn):
    # A part only the database or the server's files have: fetched over
    # SSH beforehand on the API path.
    if "db" not in req:
        return fn()
    v = req["db"].get(name)
    if v is None:
        raise Exception("no " + name)
    return v
def login():
    if req.get("mas"):
        raise Failed({"error": "the session was refused", "errcode": "M_UNKNOWN_TOKEN", "path": "/token"})
    return call("POST", "/_matrix/client/v3/login", {"type": "m.login.password", "identifier": {"type": "m.id.user", "user": req["admin"]}, "password": req["password"], "initial_device_display_name": "interzone"})["access_token"]
def total(path, user, tok):
    try:
        return call("GET", path % urllib.parse.quote(user), token=tok).get("total", -1)
    except Failed:
        return -1
def appservices():
    # The bridges' registrations name the accounts they own: exclusive
    # namespaces only, as LiveKit's and Double Puppet's cover every user.
    out = []
    try:
        import re, yaml
        cfg = yaml.safe_load(open("/data/homeserver.yaml"))
        for path in cfg.get("app_service_config_files") or []:
            try:
                reg = yaml.safe_load(open(path))
                regexes = [n["regex"] for n in (reg.get("namespaces") or {}).get("users") or [] if n.get("regex") and n.get("exclusive")]
                out.append((str(reg.get("id", path)), str(reg.get("sender_localpart", "")), regexes))
            except Exception:
                pass
    except Exception:
        pass
    return out
def database():
    # Synapse's database, read only, and its config.
    import yaml, psycopg2
    cfg = yaml.safe_load(open("/data/homeserver.yaml"))
    args = {k: v for k, v in cfg["database"]["args"].items() if k not in ("cp_min", "cp_max")}
    db = psycopg2.connect(**args)
    db.set_session(readonly=True)
    return db, cfg
def shared():
    # Who of each server's shares rooms with this server's people.
    db, cfg = database()
    me = cfg["server_name"]
    cur = db.cursor()
    cur.execute("""
SELECT substring(state_key from position(':' in state_key) + 1), count(DISTINCT room_id), count(DISTINCT state_key)
FROM current_state_events
WHERE type = 'm.room.member' AND membership = 'join' AND room_id IN (
  SELECT room_id FROM current_state_events WHERE type = 'm.room.member' AND membership = 'join' AND state_key LIKE %(local)s)
GROUP BY 1""", {"local": "%:" + me})
    out = {name: [rooms, users] for name, rooms, users in cur.fetchall()}
    db.close()
    return {"me": me, "servers": out}
def fedcheck(tok, name):
    # How this server reaches another, step by step as Synapse does it:
    # each step [what, ok, detail]; it stops at the first that fails.
    # shortcut: SRV records (_matrix-fed._tcp) aren't looked up, as Python
    # can't without dnspython; a server only reachable through one shows
    # as failing at the port.
    import re, socket, ssl, time
    steps = []
    def step(what, ok, detail):
        steps.append([what, ok, detail])
        return ok
    try:
        d = call("GET", "/_synapse/admin/v1/federation/destinations/" + urllib.parse.quote(name), token=tok)
        if d.get("failure_ts"):
            step("synapse", False, "sending fails")
        else:
            step("synapse", True, "sending works")
    except Exception:
        step("synapse", True, "never sent to")
    m = re.match(r"^(\[[^\]]+\]|[^:]+)(?::(\d+))?$", name)
    if not m:
        step("name", False, "not a server name")
        return steps
    host, port = m.group(1).strip("[]"), m.group(2)
    tls_name = host
    if not port and not re.search(r"^[0-9.]+$|:", host):
        try:
            with urllib.request.urlopen(urllib.request.Request("https://%s/.well-known/matrix/server" % host, headers={"User-Agent": "interzone"}), timeout=8) as r:
                at = json.load(r)["m.server"]
            step("well-known", True, at)
            m2 = re.match(r"^(\[[^\]]+\]|[^:]+)(?::(\d+))?$", at)
            host, port = m2.group(1).strip("[]"), m2.group(2)
            tls_name = host
        except urllib.error.HTTPError as e:
            step("well-known", True, "none (HTTP %d): port 8448 of the name" % e.code)
        except Exception as e:
            step("well-known", True, "none (%s): port 8448 of the name" % getattr(e, "reason", e))
    port = int(port or 8448)
    try:
        addrs = sorted({i[4][0] for i in socket.getaddrinfo(host, port, proto=socket.IPPROTO_TCP)}, key=lambda a: ":" in a)
        step("dns", True, host + " is " + ", ".join(addrs[:3]))
    except Exception as e:
        step("dns", False, "%s: %s" % (host, e))
        return steps
    try:
        t = time.time()
        sock = socket.create_connection((host, port), timeout=8)
        step("port", True, "%s:%d answers in %d ms" % (host, port, (time.time() - t) * 1000))
    except Exception as e:
        step("port", False, "%s:%d: %s" % (host, port, e))
        return steps
    try:
        with ssl.create_default_context().wrap_socket(sock, server_hostname=tls_name) as s:
            left = (ssl.cert_time_to_seconds(s.getpeercert()["notAfter"]) - time.time()) / 86400
            step("certificate", left > 0, "valid, %d days left" % left)
    except ssl.SSLCertVerificationError as e:
        step("certificate", False, e.verify_message or str(e))
        return steps
    except Exception as e:
        step("certificate", False, str(e))
        return steps
    try:
        with urllib.request.urlopen(urllib.request.Request("https://%s:%d/_matrix/federation/v1/version" % (host if ":" not in host else "[" + host + "]", port), headers={"User-Agent": "interzone"}), timeout=8) as r:
            v = json.load(r).get("server", {})
        step("federation", True, ("%s %s" % (v.get("name", ""), v.get("version", ""))).strip() or "answers")
    except Exception as e:
        step("federation", False, str(getattr(e, "reason", e)))
    return steps
def federation(tok, known):
    # Every server Synapse has sent to, with how that's going; who of
    # theirs shares rooms with this server's people (from the database);
    # each name's address (DNS only, for the map); and the software of the
    # working ones, as their federation API says (delegation followed,
    # SRV records aside). known is what an earlier run found for each
    # name, [addr, software, version]: those aren't looked up again, which
    # is most of the minutes this takes.
    import re, socket, ssl
    from concurrent.futures import ThreadPoolExecutor
    servers, frm = {}, "0"
    while frm is not None:
        page = call("GET", "/_synapse/admin/v1/federation/destinations?limit=500&from=" + urllib.parse.quote(str(frm)), token=tok)
        for d in page.get("destinations", []):
            servers[d["destination"]] = {"name": d["destination"], "failure": d.get("failure_ts") or 0,
                "retry_last": d.get("retry_last_ts") or 0, "retry_interval": d.get("retry_interval") or 0}
        frm = page.get("next_token")
    me = ""
    try:
        sh = part("shared", shared)
        me = sh["me"]
        for name, (rooms, users) in sh["servers"].items():
            servers.setdefault(name, {"name": name})
            servers[name]["rooms"], servers[name]["users"] = rooms, users
    except Exception:
        pass  # the list without shared rooms
    servers.pop(me, None)
    def host(name):
        # A server name is a host, an IPv4 address or [IPv6], and maybe :port.
        m = re.match(r"^(\[[^\]]+\]|[^:]+)(?::(\d+))?$", name)
        return (m.group(1).strip("[]"), m.group(2)) if m else (name, None)
    def addr(name):
        if known.get(name, [""])[0]:
            return known[name][0]
        try:
            infos = socket.getaddrinfo(host(name)[0], 443, proto=socket.IPPROTO_TCP)
            return sorted((i[4][0] for i in infos), key=lambda a: ":" in a)[0]
        except Exception:
            return ""
    ctx = ssl.create_default_context()
    def fetch(url):
        # Python's own User-Agent is refused by some (matrix.org's .well-known).
        with urllib.request.urlopen(urllib.request.Request(url, headers={"User-Agent": "interzone"}), timeout=8, context=ctx) as r:
            return json.load(r)
    def software(name):
        h, port = host(name)
        at = name if port else name + ":8448"
        if not port and not re.search(r"^[0-9.]+$|:", h):
            try:
                at = fetch("https://%s/.well-known/matrix/server" % name)["m.server"]
                if not re.search(r":\d+$", at):
                    at += ":8448"
            except Exception:
                pass
        try:
            v = fetch("https://%s/_matrix/federation/v1/version" % at).get("server", {})
            return [str(v.get("name", "")), str(v.get("version", ""))]
        except Exception:
            return None
    for s in servers.values():
        k = known.get(s["name"])
        if k and k[1]:
            s["software"] = k[1:3]
    ask = sorted((s for s in servers.values() if not s.get("failure") and s["name"] not in known),
        key=lambda s: -s.get("users", 0))[:400]
    with ThreadPoolExecutor(48) as pool:
        for s, a in zip(servers.values(), pool.map(addr, list(servers))):
            s["addr"] = a
        for s, v in zip(ask, pool.map(software, [s["name"] for s in ask])):
            if v:
                s["software"] = v
    return {"servers": list(servers.values()), "self": addr(me) if me else ""}
def room_stats():
    # Each room's creation time; the files its messages link to, as count
    # and bytes on this server's disk (remote ones as far as they're
    # cached); and its share of the database. The admin API lists a room's
    # media but not their sizes, so this asks the database, read only.
    # Encrypted messages hide their files.
    db, cfg = database()
    cur = db.cursor()
    cur.execute("""
WITH urls AS (
  SELECT DISTINCT e.room_id, substr(ej.json::jsonb #>> '{content,url}', 7) AS mxc
  FROM events e JOIN event_json ej USING (event_id)
  WHERE e.contains_url AND ej.json::jsonb #>> '{content,url}' LIKE 'mxc://%%'
), media AS (
  SELECT u.room_id, coalesce(l.media_length, r.media_length) AS len
  FROM urls u
  LEFT JOIN local_media_repository l ON split_part(u.mxc, '/', 1) = %(me)s AND l.media_id = split_part(u.mxc, '/', 2)
  LEFT JOIN remote_media_cache r ON r.media_origin = split_part(u.mxc, '/', 1) AND r.media_id = split_part(u.mxc, '/', 2)
)
SELECT c.room_id, c.created, coalesce(m.n, 0), coalesce(m.bytes, 0)
FROM (SELECT room_id, min(origin_server_ts) AS created FROM events WHERE type = 'm.room.create' AND state_key = '' GROUP BY room_id) c
LEFT JOIN (SELECT room_id, count(len) AS n, sum(len) AS bytes FROM media GROUP BY room_id) m USING (room_id)
""", {"me": cfg["server_name"]})
    out = {room: [created, [int(n), int(size)], 0, 0, {}, [0, 0]] for room, created, n, size in cur.fetchall()}
    # When each room last had an event: its newest ones are its forward
    # extremities, a handful a room, so this is quick.
    cur.execute("""SELECT x.room_id, max(e.origin_server_ts) FROM event_forward_extremities x
      JOIN events e USING (event_id) GROUP BY x.room_id""")
    for room, ts in cur.fetchall():
        if room in out:
            out[room][3] = ts or 0
    # Each table with rooms in it (10 MB or more, which is most of the
    # database), split among them by their rows there: counting rows is
    # quick, where measuring each row took minutes, and the shares add up
    # to the table's size on disk, indexes included.
    cur.execute("""SELECT c.relname, pg_total_relation_size(c.oid) FROM pg_class c
      JOIN information_schema.columns i ON i.table_name = c.relname AND i.column_name = 'room_id' AND i.table_schema = 'public'
      WHERE c.relkind = 'r' AND pg_total_relation_size(c.oid) > 10000000""")
    for table, size in cur.fetchall():
        cur.execute('SELECT room_id, count(*) FROM "%s" GROUP BY room_id' % table.replace('"', ''))
        rows = cur.fetchall()
        total = sum(n for _, n in rows) or 1
        for room, n in rows:
            if room in out:
                out[room][2] += size * n // total
    # Which servers each room's members are on, and how many on each.
    cur.execute("""SELECT room_id, substr(state_key, strpos(state_key, ':') + 1), count(*)
      FROM current_state_events WHERE type = 'm.room.member' AND membership = 'join' GROUP BY 1, 2""")
    for room, server, n in cur.fetchall():
        if room in out:
            out[room][4][server] = int(n)
    # Messages this week and the week before, for Rooms' pulse: events
    # are indexed by time, so two weeks of them are quick to count.
    import time
    week = int(time.time() * 1000) - 7 * 86400000
    cur.execute("""SELECT room_id, count(*) FILTER (WHERE origin_server_ts > %(w)s), count(*) FILTER (WHERE origin_server_ts <= %(w)s)
      FROM events WHERE type IN ('m.room.message', 'm.room.encrypted') AND origin_server_ts > %(f)s GROUP BY room_id""", {"w": week, "f": week - 7 * 86400000})
    for room, now, before in cur.fetchall():
        if room in out:
            out[room][5] = [int(now), int(before)]
    db.close()
    return out
def db_size():
    # The database's size and its biggest tables, indexes included.
    db, cfg = database()
    cur = db.cursor()
    cur.execute("SELECT pg_database_size(current_database())")
    total = cur.fetchone()[0]
    cur.execute("""SELECT c.relname, pg_total_relation_size(c.oid) FROM pg_class c
      JOIN pg_namespace n ON n.oid = c.relnamespace WHERE c.relkind = 'r' AND n.nspname = 'public' ORDER BY 2 DESC LIMIT 6""")
    tables = [[t, int(n)] for t, n in cur.fetchall()]
    db.close()
    return {"total": int(total), "tables": tables}
def daily():
    # Messages this server's people sent each day (UTC) over the last
    # year, encrypted ones included: the events index on origin_server_ts
    # keeps it to the year's rows.
    db, cfg = database()
    cur = db.cursor()
    cur.execute("""SELECT origin_server_ts / 86400000, count(*) FROM events
      WHERE origin_server_ts > (extract(epoch FROM now()) - 371 * 86400) * 1000
        AND type IN ('m.room.message', 'm.room.encrypted') AND sender LIKE %(me)s
      GROUP BY 1""", {"me": "%:" + cfg["server_name"]})
    out = {str(int(d)): int(n) for d, n in cur.fetchall()}
    db.close()
    return out
def room_daily():
    # Messages each day (UTC) over the last 14 days in the 8 rooms with
    # the most, from anyone, with the rooms' names.
    db, cfg = database()
    cur = db.cursor()
    cur.execute("""SELECT room_id, origin_server_ts / 86400000, count(*) FROM events
      WHERE origin_server_ts > (extract(epoch FROM now()) - 14 * 86400) * 1000
        AND type IN ('m.room.message', 'm.room.encrypted')
      GROUP BY 1, 2""")
    rooms = {}
    for r, d, n in cur.fetchall():
        rooms.setdefault(r, {})[str(int(d))] = int(n)
    top = sorted(rooms, key=lambda r: -sum(rooms[r].values()))[:8]
    names = {}
    if top:
        cur.execute("SELECT room_id, name FROM room_stats_state WHERE room_id = ANY(%s)", (top,))
        names = {r: n for r, n in cur.fetchall() if n}
    db.close()
    return [{"id": r, "name": names.get(r, ""), "days": rooms[r]} for r in top]
def people():
    # Accounts (not deactivated, guests or bridged), and those seen in the
    # last 30 days.
    db, cfg = database()
    cur = db.cursor()
    cur.execute("""SELECT (SELECT count(*) FROM users WHERE deactivated = 0 AND is_guest = 0 AND appservice_id IS NULL),
      (SELECT count(DISTINCT user_id) FROM user_ips WHERE last_seen > (extract(epoch FROM now()) - 30 * 86400) * 1000)""")
    n, active = cur.fetchone()
    db.close()
    return {"all": int(n), "active": int(active)}
def media_stats():
    # What the media store holds, from the database, read only: this
    # server's uploads (by who uploaded them) and the copies cached from
    # other servers (by where they're from), each with how much of it
    # nobody has looked at lately. Files only; thumbnails come on top.
    import time
    db, cfg = database()
    cur = db.cursor()
    now = int(time.time() * 1000)
    day = 86400 * 1000
    def ages(table):
        cur.execute("SELECT count(*), coalesce(sum(media_length), 0), " +
            ", ".join("coalesce(sum(media_length) FILTER (WHERE coalesce(last_access_ts, 0) < %d), 0)" % (now - d * day) for d in (30, 90, 365)) +
            " FROM " + table)
        return [int(x) for x in cur.fetchone()]
    out = {"local": ages("local_media_repository"), "remote": ages("remote_media_cache")}
    cur.execute("SELECT count(*) FROM local_media_repository WHERE quarantined_by IS NOT NULL")
    out["quarantined"] = cur.fetchone()[0]
    cur.execute("""SELECT user_id, count(*), coalesce(sum(media_length), 0), max(created_ts) FROM local_media_repository
      WHERE user_id IS NOT NULL GROUP BY 1 ORDER BY 3 DESC LIMIT 300""")
    out["users"] = [[u, n, int(b), t or 0] for u, n, b, t in cur.fetchall()]
    cur.execute("""SELECT media_origin, count(*), coalesce(sum(media_length), 0), max(last_access_ts) FROM remote_media_cache
      GROUP BY 1 ORDER BY 3 DESC LIMIT 300""")
    out["servers"] = [[o, n, int(b), t or 0] for o, n, b, t in cur.fetchall()]
    db.close()
    return out
def activity(col):
    # Messages a day over the last year, from the database, of a person
    # (col sender) or in a room (col room_id), and when the last was sent.
    db, cfg = database()
    cur = db.cursor()
    cur.execute("SET statement_timeout = 30000")
    where = """origin_server_ts > (extract(epoch FROM now()) - 371 * 86400) * 1000
      AND type IN ('m.room.message', 'm.room.encrypted') AND """ + col + " = %(id)s"
    cur.execute("SELECT origin_server_ts / 86400000, count(*), max(origin_server_ts) FROM events WHERE " + where + " GROUP BY 1", {"id": req["id"]})
    rows = cur.fetchall()
    out = {"days": {str(int(d)): int(n) for d, n, _ in rows}, "last": max([int(t) for _, _, t in rows] or [0])}
    return db, cur, out
def user_db():
    db, cur, out = activity("sender")
    # Their power in each room they're in, above the default.
    cur.execute("""SELECT c.room_id, ej.json::jsonb #>> ARRAY['content', 'users', %(id)s] FROM current_state_events c
      JOIN event_json ej USING (event_id) WHERE c.type = 'm.room.power_levels' AND c.room_id IN
      (SELECT room_id FROM current_state_events WHERE type = 'm.room.member' AND state_key = %(id)s AND membership = 'join')""", {"id": req["id"]})
    out["power"] = {r: int(float(l)) for r, l in cur.fetchall() if l is not None}
    # Their first membership: the room they came in by, and who invited them.
    cur.execute("""SELECT m.room_id, m.sender, m.membership FROM room_memberships m JOIN events e USING (event_id)
      WHERE m.user_id = %(id)s ORDER BY e.stream_ordering LIMIT 1""", {"id": req["id"]})
    out["first"] = list(cur.fetchone() or [])
    db.close()
    return out
def room_db():
    db, cur, out = activity("room_id")
    cur.execute("SELECT count(*) FROM event_forward_extremities WHERE room_id = %(id)s", {"id": req["id"]})
    out["extremities"] = cur.fetchone()[0]
    # The spaces that list it as theirs.
    cur.execute("""SELECT c.room_id FROM current_state_events c JOIN event_json ej USING (event_id)
      WHERE c.type = 'm.space.child' AND c.state_key = %(id)s AND ej.json::jsonb #> '{content,via}' IS NOT NULL""", {"id": req["id"]})
    out["parents"] = [r for r, in cur.fetchall()]
    db.close()
    return out
def gather(tok, calls, dbpart, fn):
    # Each call at once; one that fails is left out.
    from concurrent.futures import ThreadPoolExecutor
    def get(path):
        try:
            return call("GET", path, token=tok)
        except Failed:
            return None
    with ThreadPoolExecutor(8) as pool:
        out = dict(zip(calls, pool.map(get, calls.values())))
    try:
        out["db"] = part(dbpart, fn)
    except Exception:
        out["db"] = None
    return out
def run(tok):
    if req["op"] == "user_details":
        q, a = urllib.parse.quote(req["id"]), "/_synapse/admin/"
        out = gather(tok, {"user": a + "v2/users/" + q, "devices": a + "v2/users/" + q + "/devices", "whois": a + "v1/whois/" + q,
            "rooms": a + "v1/users/" + q + "/joined_rooms", "account": a + "v1/users/" + q + "/accountdata",
            "media": a + "v1/users/" + q + "/media?limit=8&order_by=created_ts&dir=b", "ratelimit": a + "v1/users/" + q + "/override_ratelimit",
            "pushers": a + "v1/users/" + q + "/pushers", "reporter": a + "v1/event_reports?limit=100&dir=b&user_id=" + q,
            "sender": a + "v1/event_reports?limit=100&dir=b&event_sender_user_id=" + q}, "user_db", user_db)
        # Of their account data, only which rooms are direct chats.
        direct = ((out.pop("account") or {}).get("account_data") or {}).get("global", {}).get("m.direct") or {}
        out["dms"] = sorted({r for rooms in direct.values() if isinstance(rooms, list) for r in rooms if isinstance(r, str)})
        return out
    if req["op"] == "room_details":
        q, a = urllib.parse.quote(req["id"]), "/_synapse/admin/v1/"
        out = gather(tok, {"room": a + "rooms/" + q, "state": a + "rooms/" + q + "/state", "members": a + "rooms/" + q + "/members",
            "reports": a + "event_reports?limit=100&dir=b&room_id=" + q}, "room_db", room_db)
        # The state, cut to what the card shows: a big room's is megabytes.
        changes, servers, power, children, parent = [], {}, {}, [], []
        for e in (out.pop("state") or {}).get("state", []):
            t, k, c = e.get("type"), e.get("state_key", ""), e.get("content") or {}
            if t == "m.room.member":
                changes.append([k, c.get("membership", ""), e.get("origin_server_ts", 0)])
                if c.get("membership") == "join":
                    servers[k.split(":", 1)[-1]] = servers.get(k.split(":", 1)[-1], 0) + 1
            elif t == "m.room.power_levels":
                d = c.get("users_default", 0)
                power = {u: l for u, l in (c.get("users") or {}).items() if isinstance(l, int) and l > d}
            elif t == "m.space.child" and c.get("via"):
                children.append(k)
            elif t == "m.space.parent" and c.get("via"):
                parent.append(k)
        changes.sort(key=lambda x: -x[2])
        out["inside"] = {"changes": changes[:20], "servers": servers, "power": power, "children": children, "parent": parent}
        members = (out.pop("members") or {}).get("members") or []
        out["local"] = [m for m in members if m.endswith(":" + req["server"])]
        return out
    if req["op"] == "list":
        users, frm = [], "0"
        while frm is not None:
            page = call("GET", "/_synapse/admin/v2/users?guests=false&deactivated=true&limit=500&from=" + urllib.parse.quote(str(frm)), token=tok)
            users += page.get("users", [])
            frm = page.get("next_token")
        import re
        try:
            services = [(sid, sender, [re.compile(x) for x in regexes]) for sid, sender, regexes in part("appservices", appservices)]
        except Exception:
            services = []
        people = []
        for u in users:
            u["appservice"], u["bot"] = "", False
            local = u["name"][1:].split(":", 1)[0]
            for sid, sender, regexes in services:
                if local == sender or any(r.match(u["name"]) for r in regexes):
                    u["appservice"], u["bot"] = sid, local == sender
                    break
            if not u["appservice"] and len(people) < 300:
                people.append(u)
        def details(u):
            u["rooms"] = total("/_synapse/admin/v1/users/%s/joined_rooms", u["name"], tok)
            u["devices"] = total("/_synapse/admin/v2/users/%s/devices", u["name"], tok)
            try:
                d = call("GET", "/_synapse/admin/v2/users/" + urllib.parse.quote(u["name"]), token=tok)
                u["threepids"] = [t.get("address", "") for t in d.get("threepids") or []]
            except Failed:
                pass
        # A few at a time: one by one, each person costs three round trips.
        from concurrent.futures import ThreadPoolExecutor
        with ThreadPoolExecutor(8) as pool:
            list(pool.map(details, people))
        media, frm = {}, "0"
        try:
            while frm is not None:
                page = call("GET", "/_synapse/admin/v1/statistics/users/media?limit=500&from=" + urllib.parse.quote(str(frm)), token=tok)
                for m in page.get("users", []):
                    media[m["user_id"]] = [m.get("media_count", 0), m.get("media_length", 0)]
                frm = page.get("next_token")
        except Failed:
            pass
        for u in users:
            u["media"] = media.get(u["name"], [0, 0])
        rooms = -1
        try:
            rooms = call("GET", "/_synapse/admin/v1/rooms?limit=1", token=tok).get("total_rooms", -1)
        except Failed:
            pass
        return {"users": users, "rooms": rooms}
    if req["op"] == "logout_all":
        me = call("GET", "/_matrix/client/v3/account/whoami", token=tok).get("device_id")
        path = "/_synapse/admin/v2/users/" + urllib.parse.quote(req["user"])
        devices = [d["device_id"] for d in call("GET", path + "/devices", token=tok).get("devices", []) if d["device_id"] != me]
        if devices:
            call("POST", path + "/delete_devices", {"devices": devices}, token=tok)
        return {"ok": True, "count": len(devices)}
    if req["op"] == "rooms":
        rooms, frm = [], 0
        while frm is not None:
            page = call("GET", "/_synapse/admin/v1/rooms?order_by=size&limit=500&from=%d" % frm, token=tok)
            rooms += page.get("rooms", [])
            frm = page.get("next_batch")
        def blocked(r):
            try:
                r["blocked"] = call("GET", "/_synapse/admin/v1/rooms/%s/block" % urllib.parse.quote(r["room_id"]), token=tok).get("block", False)
            except Failed:
                pass
        def children(r):
            # A space's rooms: its m.space.child events still pointing somewhere.
            try:
                state = call("GET", "/_synapse/admin/v1/rooms/%s/state" % urllib.parse.quote(r["room_id"]), token=tok).get("state", [])
                r["children"] = [e["state_key"] for e in state if e.get("type") == "m.space.child" and (e.get("content") or {}).get("via")]
            except Failed:
                pass
        from concurrent.futures import ThreadPoolExecutor
        with ThreadPoolExecutor(8) as pool:
            list(pool.map(blocked, rooms[:300]))
            list(pool.map(children, [r for r in rooms if r.get("room_type") == "m.space"][:300]))
        try:
            stats = part("room_stats", room_stats)
            for r in rooms:
                if r["room_id"] in stats:
                    r["created"], r["media"], r["data"], r["active"], r["servers"], r["pulse"] = (stats[r["room_id"]] + [None])[:6]
        except Exception:
            pass  # the list without dates and media
        return {"rooms": rooms}
    if req["op"] == "federation":
        return federation(tok, req.get("known") or {})
    if req["op"] == "media":
        return media_stats()
    if req["op"] == "delete_user_media":
        # The admin API deletes a page of a user's files a call.
        path, n = "/_synapse/admin/v1/users/%s/media?limit=500" % urllib.parse.quote(req["user"]), 0
        while True:
            got = call("DELETE", path, token=tok).get("total", 0)
            n += got
            if not got:
                return {"result": {"total": n}}
    if req["op"] == "reports":
        reps = call("GET", "/_synapse/admin/v1/event_reports?dir=b&limit=200", token=tok).get("event_reports", [])
        def event(r):
            try:
                r["event_json"] = call("GET", "/_synapse/admin/v1/event_reports/%d" % r["id"], token=tok).get("event_json") or {}
            except Failed:
                pass
        from concurrent.futures import ThreadPoolExecutor
        with ThreadPoolExecutor(8) as pool:
            list(pool.map(event, reps))
        return {"reports": reps}
    if req["op"] == "avatar":
        # A person's or a room's picture, as a small thumbnail, base64.
        import base64, re
        q = urllib.parse.quote
        if req["id"].startswith("@"):
            mxc = call("GET", "/_synapse/admin/v2/users/" + q(req["id"]), token=tok).get("avatar_url")
        else:
            mxc = call("GET", "/_synapse/admin/v1/rooms/" + q(req["id"]), token=tok).get("avatar")
        # Anyone sets their picture: only a plain mxc:// URL is fetched (with the admin's token).
        if not re.fullmatch(r"mxc://[A-Za-z0-9.:\[\]-]+/[A-Za-z0-9_-]+", mxc or ""):
            return {"image": ""}
        for p in ("/_matrix/client/v1/media/thumbnail/", "/_matrix/media/v3/thumbnail/"):
            r = urllib.request.Request(base + p + mxc[6:] + "?width=256&height=256&method=crop", headers={"Authorization": "Bearer " + tok, "User-Agent": "interzone"})
            try:
                with urllib.request.urlopen(r, timeout=30, context=tls) as resp:
                    return {"image": base64.b64encode(resp.read(1 << 20)).decode()}
            except Exception:
                pass
        return {"image": ""}
    if req["op"] == "fedcheck":
        return {"steps": fedcheck(tok, req["name"])}
    if req["op"] == "calls":
        return {"results": [call(c["method"], c["path"], c.get("body"), token=tok) for c in req["calls"]]}
    if req["op"] == "call":
        return {"result": call(req["method"], req["path"], req.get("body"), token=tok)}
    call("PUT", "/_synapse/admin/v2/users/" + urllib.parse.quote(req["user"]), req["body"], token=tok)
    return {"ok": True}
if req["op"] == "db":
    # The parts the API path asks of the database and files, over SSH.
    out = {}
    for name in req["parts"]:
        try:
            out[name] = {"user_db": user_db, "room_db": room_db, "appservices": appservices, "room_stats": room_stats, "shared": shared, "db_size": db_size, "daily": daily, "room_daily": room_daily, "people": people}[name]()
        except Exception:
            out[name] = None
    print(json.dumps({"db": out}))
    sys.exit(0)
try:
    tok = req.get("token") or login()
    try:
        out = run(tok)
    except Failed as e:
        if e.args[0]["errcode"] != "M_UNKNOWN_TOKEN" or not req.get("token"):
            raise
        tok = login()
        out = run(tok)
    out["token"] = tok
    print(json.dumps(out))
except Failed as e:
    print(json.dumps(e.args[0]))
`

const adminPlay = `- name: interzone admin
  hosts: matrix_servers
  become: true
  gather_facts: false
  tasks:
    - block:
        - name: interzone request
          ansible.builtin.copy:
            content: "{{ interzone_request | to_json }}"
            dest: "{{ interzone_request_file }}"
            mode: "0600"
          no_log: true

        - name: interzone admin
          ansible.builtin.shell: docker exec -i matrix-synapse python3 -c "$IZ_SCRIPT" < "{{ interzone_request_file }}"
          environment:
            IZ_SCRIPT: "{{ interzone_script }}"
          changed_when: false
      always:
        - name: interzone cleanup
          ansible.builtin.file:
            path: "{{ interzone_request_file }}"
            state: absent
`

func adminCall(ctx context.Context, c *config.Config, login *AdminLogin, req map[string]any) (out json.RawMessage, err error) {
	defer func(start time.Time) {
		attrs := []any{"op", req["op"], "took", time.Since(start).Round(time.Millisecond).String()}
		if err != nil {
			attrs = append(attrs, "err", err.Error())
		}
		slog.Debug("admin call", attrs...)
	}(time.Now())
	if ReadOnly && auditWhat(req) != "" {
		return nil, ErrReadOnly
	}
	if what := auditWhat(req); what != "" {
		defer func() { audit(c, login.User, login.used, what, err) }()
	}
	if RoomAdmin(c) {
		login.used = "admin room"
		return adminRoomCall(ctx, c, req)
	}
	if !HasAdminAPI(c) {
		return nil, fmt.Errorf("user admin needs Synapse's admin API")
	}
	if c.APIOnly && c.APIToken == "" {
		return nil, fmt.Errorf("paste an admin's access token: k on Users")
	}
	if c.Homeserver != "synapse" && (c.APIToken == "" || !AdminAPIOpen(c)) {
		return nil, fmt.Errorf("%s's admin API is reached over HTTPS: press k on Users to serve it and paste an admin's token", hsName(c.Homeserver))
	}
	if login.Via == "api" && (c.APIToken == "" || !AdminAPIOpen(c)) {
		return nil, fmt.Errorf("this tab uses the admin API: press k on Users to serve it and paste an admin's token, or ctrl+t to use the playbook")
	}
	mas := UsesMAS(c) && !c.APIOnly && login.Via != "api"
	if mas && login.Token == "" {
		if err := masSession(ctx, c, login); err != nil {
			return nil, err
		}
	}
	out, e, err := adminRun(ctx, c, login, req, mas)
	if err == nil && mas && e.Errcode == "M_UNKNOWN_TOKEN" {
		// The session ended (MAS was reset, or the user signed it out): get a new one.
		if err := masSession(ctx, c, login); err != nil {
			return nil, err
		}
		out, e, err = adminRun(ctx, c, login, req, mas)
	}
	if err != nil {
		return nil, err
	}
	if e.Error != "" {
		if strings.HasSuffix(e.Path, "/login") || e.Path == "/token" {
			login.Token = ""
			return nil, ErrAdminLogin{e.Error}
		}
		return nil, fmt.Errorf("%s", e.Error)
	}
	return out, nil
}

type adminError struct{ Error, Errcode, Path, Token string }

func adminRun(ctx context.Context, c *config.Config, login *AdminLogin, req map[string]any, mas bool) (json.RawMessage, adminError, error) {
	login.used = "admin API"
	if login.Via != "ssh" {
		if out, e, err, ok := adminOverAPI(ctx, c, login, req); ok {
			return out, e, err
		}
	}
	login.used = "playbook over SSH"
	if c.APIOnly {
		return nil, adminError{}, fmt.Errorf("that needs SSH to the server, and interzone only reaches this one through its admin API")
	}
	if login.Via == "api" {
		return nil, adminError{}, fmt.Errorf("that needs SSH to the server: ctrl+t switches this tab to the playbook")
	}
	return adminOverSSH(ctx, c, login, req, mas)
}

// SynapseAdminAPIVar exposes Synapse's admin API on its public hostname.
const SynapseAdminAPIVar = "matrix_synapse_container_labels_public_client_synapse_admin_api_enabled"

// HasAdminAPI is whether the homeserver serves Synapse's admin API:
// Synapse, and Tuwunel, which serves most of it (no quarantine).
func HasAdminAPI(c *config.Config) bool {
	return c.Homeserver == "synapse" || c.Homeserver == "tuwunel"
}

// AdminAPIVar exposes the homeserver's admin API on its public hostname.
func AdminAPIVar(c *config.Config) string {
	if c.Homeserver == "tuwunel" {
		return "matrix_tuwunel_container_labels_public_client_synapse_admin_api_enabled"
	}
	return SynapseAdminAPIVar
}

// AdminAPIOpen is whether the homeserver's admin API answers on its
// public hostname: turned on in Users, or by an admin web app.
func AdminAPIOpen(c *config.Config) bool {
	return HasAdminAPI(c) && (c.APIOnly || c.Overrides[AdminAPIVar(c)] == "true" || c.Components["ketesa"] || c.Components["element-admin"])
}

// adminParts are the ops the API path does, with what each needs from
// the database and the server's files, which the API hasn't: fetched over
// SSH first. Media's figures are all from the database, so it isn't here.
var adminParts = map[string][]string{"list": {"appservices"}, "rooms": {"room_stats"}, "federation": {"shared"},
	"call": nil, "calls": nil, "reports": nil, "avatar": nil, "user_details": {"user_db"}, "room_details": {"room_db"}, "logout_all": nil, "delete_user_media": nil, "update": nil}

// adminAPIBase is where the homeserver's public admin API is.
var adminAPIBase = func(c *config.Config) string {
	if c.APIBase != "" {
		return strings.TrimRight(c.APIBase, "/")
	}
	return map[bool]string{true: "http://", false: "https://"}[c.SSL.Mode == "none"] + c.ClientHost()
}

var (
	apiDownMu sync.Mutex
	apiDown   = map[string]time.Time{} // when each server's admin API last didn't answer
)

// adminOverAPI runs the admin script on this computer against the public
// admin API with the pasted token. ok is false when that isn't set up or
// doesn't answer, for SSH to do it.
func adminOverAPI(ctx context.Context, c *config.Config, login *AdminLogin, req map[string]any) (json.RawMessage, adminError, error, bool) {
	var e adminError
	op, _ := req["op"].(string)
	parts, known := adminParts[op]
	if c.APIToken == "" || !AdminAPIOpen(c) || !known {
		return nil, e, nil, false
	}
	base := adminAPIBase(c)
	forced := login.Via == "api"
	apiDownMu.Lock()
	down := time.Since(apiDown[base]) < 5*time.Minute && !forced
	apiDownMu.Unlock()
	if down {
		return nil, e, nil, false
	}
	local := maps.Clone(req)
	if c.Homeserver != "synapse" || c.APIOnly || forced {
		local["db"] = map[string]any{} // no Postgres of Synapse's to read: without those figures
	} else if len(parts) > 0 {
		out, _, err := adminOverSSH(ctx, c, login, map[string]any{"op": "db", "parts": parts, "id": req["id"]}, false)
		var v struct{ DB json.RawMessage }
		switch {
		case err != nil && strings.HasSuffix(op, "_details"):
			local["db"] = map[string]any{} // the details without the database's figures
		case err != nil:
			return nil, e, err, true
		default:
			_ = json.Unmarshal(out, &v)
			local["db"] = v.DB
		}
	}
	local["base"], local["token"], local["mas"] = base, c.APIToken, true // the pasted token only: no logging in
	local["insecure"] = c.SSL.Mode == "selfsigned"
	body, _ := json.Marshal(local)
	cmd := logx.CommandContext(ctx, "python3", "-c", adminScript)
	cmd.Stdin = bytes.NewReader(body)
	out, err := cmd.Output()
	if err != nil && forced {
		return nil, e, fmt.Errorf("the admin API needs python3 on this computer: %w", err), true
	}
	if err != nil {
		return nil, e, nil, false // no python3 here, or it broke: SSH
	}
	out = bytes.TrimSpace(out)
	if json.Unmarshal(out, &e) != nil {
		return nil, e, fmt.Errorf("unexpected answer from the admin API: %.200s", out), true
	}
	switch {
	case e.Errcode == "IZ_UNREACHABLE" && (c.APIOnly || forced):
		return nil, e, fmt.Errorf("%s", e.Error), true
	case e.Errcode == "IZ_UNREACHABLE" && c.Homeserver != "synapse":
		return nil, e, fmt.Errorf("%s (served from the next Update after turning it on with k on Users)", e.Error), true
	case e.Errcode == "IZ_UNREACHABLE":
		apiDownMu.Lock()
		apiDown[base] = time.Now()
		apiDownMu.Unlock()
		return nil, e, nil, false
	case e.Errcode == "M_UNKNOWN_TOKEN" || e.Path == "/token":
		return nil, e, fmt.Errorf("the admin API token pasted in Users was refused: paste a new one (k in Users)"), true
	}
	e.Token = "" // the pasted token isn't a session to keep
	return json.RawMessage(out), e, nil, true
}

func adminOverSSH(ctx context.Context, c *config.Config, login *AdminLogin, req map[string]any, mas bool) (json.RawMessage, adminError, error) {
	var e adminError
	req["admin"], req["password"], req["token"], req["mas"] = login.User, login.Password, login.Token, mas
	out, err := adminDirect(ctx, c, req)
	if err != nil {
		return nil, e, err
	}
	if json.Unmarshal([]byte(out), &e) != nil {
		return nil, e, fmt.Errorf("unexpected answer from the admin API: %.200s", out)
	}
	if e.Token != "" {
		login.Token = e.Token
	}
	return json.RawMessage(out), e, nil
}

// adminDirect runs the admin script in the Synapse container, the
// request on stdin: straight (direct.go), or as a playbook when that
// can't reach the server.
func adminDirect(ctx context.Context, c *config.Config, req map[string]any) (string, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return "", err
	}
	out, _, ran, err := onServer(ctx, c, "docker exec -i matrix-synapse python3 -c "+shellQuote(adminScript), string(body))
	switch {
	case !ran:
		return adminPlaybook(ctx, c, req)
	case strings.Contains(fmt.Sprint(err), "No such container"):
		return "", fmt.Errorf("start Synapse under Maintenance › Services: it isn't running on the server")
	case strings.TrimSpace(out) != "":
		return strings.TrimSpace(out), nil // the script's answer, an error among them
	}
	return "", err
}

// adminPlaybook is adminDirect through a playbook, which knows how to
// reach the server however its inventory says.
func adminPlaybook(ctx context.Context, c *config.Config, req map[string]any) (string, error) {
	// A file of its own: the card's details and picture are asked at once.
	file := fmt.Sprintf("/matrix/.interzone-admin-request-%d.json", rand.Uint64())
	res, err := runPlayJSON(ctx, c, "admin", adminPlay, map[string]any{"interzone_request": req, "interzone_script": adminScript, "interzone_request_file": file})
	if err != nil {
		switch {
		case strings.Contains(err.Error(), "No such container"):
			return "", fmt.Errorf("start Synapse under Maintenance › Services: it isn't running on the server")
		case strings.HasPrefix(err.Error(), "interzone request:"):
			// no_log hides the reason; it can only be the file write.
			return "", fmt.Errorf("couldn't write to /matrix on the server: is Matrix installed there, and can the SSH user become root?")
		}
		return "", err
	}
	return strings.TrimSpace(res["interzone admin"].String("stdout")), nil
}

// ListUsers returns every account on the server, deactivated ones
// included, with what they use: rooms, sessions and media.
func ListUsers(ctx context.Context, c *config.Config, login *AdminLogin) (*UserList, error) {
	// MAS decides who may act as a server admin, not Synapse; ask it
	// alongside the list rather than after it.
	var admins map[string]bool
	var adminsErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		if UsesMAS(c) {
			admins, adminsErr = masAdmins(ctx, c)
		}
	}()
	out, err := adminCall(ctx, c, login, map[string]any{"op": "list"})
	<-done
	if err != nil {
		return nil, err
	}
	if adminsErr != nil {
		return nil, adminsErr
	}
	return parseUsers(out, admins)
}

// parseUsers reads the admin script's list; admins, if set, overrides who
// is an admin.
func parseUsers(out []byte, admins map[string]bool) (*UserList, error) {
	var v struct {
		Users []struct {
			Name         string   `json:"name"`
			DisplayName  string   `json:"displayname"`
			Admin        any      `json:"admin"`
			Deactivated  any      `json:"deactivated"`
			Created      int64    `json:"creation_ts"`
			LastSeen     int64    `json:"last_seen_ts"`
			Appservice   string   `json:"appservice"`
			Bot          bool     `json:"bot"`
			Rooms        *int     `json:"rooms"`
			Devices      *int     `json:"devices"`
			Media        []int64  `json:"media"`
			Threepids    []string `json:"threepids"`
			UserType     string   `json:"user_type"`
			Locked       any      `json:"locked"`
			ShadowBanned any      `json:"shadow_banned"`
			Avatar       string   `json:"avatar_url"`
		} `json:"users"`
		Rooms *int `json:"rooms"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return nil, fmt.Errorf("couldn't read the user list: %w", err)
	}
	list := &UserList{Users: make([]MatrixUser, 0, len(v.Users)), Rooms: -1}
	if v.Rooms != nil {
		list.Rooms = *v.Rooms
	}
	count := func(n *int) int {
		if n == nil {
			return -1
		}
		return *n
	}
	for _, u := range v.Users {
		admin := truthy(u.Admin)
		if admins != nil {
			admin = admins[localpart(u.Name)]
		}
		mu := MatrixUser{ID: u.Name, DisplayName: Printable(u.DisplayName), Admin: admin,
			Deactivated: truthy(u.Deactivated), Created: msTime(u.Created), LastSeen: msTime(u.LastSeen),
			Bridge: u.Appservice, Bot: u.Bot, Rooms: count(u.Rooms), Devices: count(u.Devices),
			Emails: u.Threepids, Type: u.UserType, Locked: truthy(u.Locked), ShadowBanned: truthy(u.ShadowBanned), Avatar: u.Avatar != ""}
		if len(u.Media) == 2 {
			mu.MediaCount, mu.MediaBytes = int(u.Media[0]), u.Media[1]
		}
		list.Users = append(list.Users, mu)
	}
	return list, nil
}

// SignOutEverywhere ends all of a user's sessions, leaving the password
// alone. interzone's own session stays when it's the admin's.
func SignOutEverywhere(ctx context.Context, c *config.Config, login *AdminLogin, userID string) error {
	if UsesMAS(c) {
		_, err := masRun(ctx, c, false, "kill-sessions", localpart(userID))
		return err
	}
	_, err := adminCall(ctx, c, login, map[string]any{"op": "logout_all", "user": userID})
	return err
}

// UpdateUser changes an account: {"admin": true}, {"deactivated": true},
// {"password": "…", "logout_devices": true}.
func UpdateUser(ctx context.Context, c *config.Config, login *AdminLogin, userID string, body map[string]any) error {
	if UsesMAS(c) {
		return masUpdate(ctx, c, userID, body)
	}
	_, err := adminCall(ctx, c, login, map[string]any{"op": "update", "user": userID, "body": body})
	return err
}

func truthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0
	}
	return false
}

// msTime converts a Synapse timestamp, which is in seconds for creation_ts
// and milliseconds for last_seen_ts.
func msTime(n int64) time.Time {
	switch {
	case n <= 0:
		return time.Time{}
	case n < 1e11:
		return time.Unix(n, 0)
	}
	return time.UnixMilli(n)
}

// Avatar is the picture of a person (@…) or room (!…) as a small
// thumbnail, nil when there's none. Synapse only.
func Avatar(ctx context.Context, c *config.Config, login *AdminLogin, id string) ([]byte, error) {
	if RoomAdmin(c) {
		return nil, nil // the admin room has no command for it
	}
	out, err := adminCall(ctx, c, login, map[string]any{"op": "avatar", "id": id})
	if err != nil {
		return nil, err
	}
	var v struct{ Image []byte }
	if err := json.Unmarshal(out, &v); err != nil {
		return nil, fmt.Errorf("couldn't read the picture: %w", err)
	}
	return v.Image, nil
}
