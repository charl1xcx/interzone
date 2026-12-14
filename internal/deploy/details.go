package deploy

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"interzone/internal/config"
)

// Messages are those sent a day over the last year, from the database:
// nil Days when it couldn't be read (the public admin API alone).
type Messages struct {
	Days map[int]int // days since 1970 (UTC) → messages
	Last time.Time   // the last one, within the year
}

// Since sums the messages of the last n days.
func (a Messages) Since(n int) int {
	today, sum := int(time.Now().Unix()/86400), 0
	for d, c := range a.Days {
		if d > today-n {
			sum += c
		}
	}
	return sum
}

// Upload is one of a person's files.
type Upload struct {
	Name, Type string
	Bytes      int64
	At         time.Time
}

// IPSeen is an address a person connected from, and with what.
type IPSeen struct {
	IP, Agent string
	At        time.Time
}

// UserDetails is all Users' card shows of a person beyond the list.
type UserDetails struct {
	External             []string // SSO: "provider: id"
	Guest, Erased        bool
	Suspended            bool
	Consent              string // the privacy policy version accepted
	Sessions             []Session
	IPs                  []IPSeen // newest first
	Rooms                []string // joined
	DMs                  []string // direct chats, of Rooms or not
	Power                map[string]int
	Uploads              []Upload // newest first
	RateLimit            string   // "" when the default
	Pushers              []string // apps that get their notifications
	Reported, ReportedBy []Report // their messages reported; reports they made
	FirstRoom, InvitedBy string   // the room they came in by, and who invited them there
	Messages
}

// RoomDetails is all Rooms' card shows of a room beyond the list.
type RoomDetails struct {
	Topic, JoinRule, History, Guests string
	Version, Type, Encryption        string
	Directory                        bool
	Inside                           RoomInside
	Local                            []string // this server's members
	Children, Parents                []string // rooms in it (a space), spaces it's in
	Reports                          []Report
	Extremities                      int // -1 unknown
	Messages
}

type detailsDB struct {
	Days        map[string]int
	Last        int64
	Power       map[string]int
	Extremities *int
	Parents     []string
	First       []string // a person's first membership: room, sender, membership
}

func (d *detailsDB) activity() Messages {
	if d == nil {
		return Messages{}
	}
	a := Messages{Days: map[int]int{}, Last: msTime(d.Last)}
	for k, n := range d.Days {
		if day, err := strconv.Atoi(k); err == nil {
			a.Days[day] = n
		}
	}
	return a
}

type reportsJSON struct {
	Reports []struct {
		ID       int64  `json:"id"`
		At       int64  `json:"received_ts"`
		Room     string `json:"room_id"`
		Name     string `json:"name"`
		Event    string `json:"event_id"`
		Reporter string `json:"user_id"`
		Sender   string `json:"sender"`
		Reason   string `json:"reason"`
	} `json:"event_reports"`
}

// of are the reports whose field picks equals want: the admin API's
// filters match on part of an ID.
func (r *reportsJSON) of(want string, pick func(Report) string) []Report {
	var out []Report
	if r == nil {
		return nil
	}
	for _, e := range r.Reports {
		rep := Report{ID: e.ID, At: msTime(e.At), Room: e.Room, RoomName: Printable(e.Name), Event: e.Event,
			Reporter: Printable(e.Reporter), Sender: Printable(e.Sender), Reason: Printable(e.Reason)}
		if pick(rep) == want {
			out = append(out, rep)
		}
	}
	return out
}

// ReadUserDetails fetches all there is to show about a person.
func ReadUserDetails(ctx context.Context, c *config.Config, login *AdminLogin, id string) (*UserDetails, error) {
	out, err := adminCall(ctx, c, login, map[string]any{"op": "user_details", "id": id})
	if err != nil {
		return nil, err
	}
	return parseUserDetails(out, id)
}

func parseUserDetails(out []byte, id string) (*UserDetails, error) {
	var v struct {
		User *struct {
			External []struct {
				Auth string `json:"auth_provider"`
				ID   string `json:"external_id"`
			} `json:"external_ids"`
			Guest     any    `json:"is_guest"`
			Erased    bool   `json:"erased"`
			Suspended bool   `json:"suspended"`
			Consent   string `json:"consent_version"`
		}
		Devices *struct {
			Devices []struct {
				ID       string `json:"device_id"`
				Name     string `json:"display_name"`
				IP       string `json:"last_seen_ip"`
				Agent    string `json:"last_seen_user_agent"`
				LastSeen int64  `json:"last_seen_ts"`
			} `json:"devices"`
		}
		Whois *struct {
			Devices map[string]struct {
				Sessions []struct {
					Connections []struct {
						IP    string `json:"ip"`
						At    int64  `json:"last_seen"`
						Agent string `json:"user_agent"`
					} `json:"connections"`
				} `json:"sessions"`
			} `json:"devices"`
		}
		Rooms *struct {
			Joined []string `json:"joined_rooms"`
		}
		DMs   []string `json:"dms"`
		Media *struct {
			Media []struct {
				Name    string `json:"upload_name"`
				Type    string `json:"media_type"`
				Length  int64  `json:"media_length"`
				Created int64  `json:"created_ts"`
			} `json:"media"`
		}
		RateLimit *struct {
			PerSecond *float64 `json:"messages_per_second"`
			Burst     *int     `json:"burst_count"`
		}
		Pushers *struct {
			Pushers []struct {
				App    string `json:"app_display_name"`
				Device string `json:"device_display_name"`
				Kind   string `json:"kind"`
			} `json:"pushers"`
		}
		Reporter, Sender *reportsJSON
		DB               *detailsDB
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return nil, fmt.Errorf("couldn't read the details: %w", err)
	}
	d := &UserDetails{DMs: v.DMs, Messages: v.DB.activity()}
	if u := v.User; u != nil {
		for _, e := range u.External {
			d.External = append(d.External, Printable(e.Auth+": "+e.ID))
		}
		d.Guest, d.Erased, d.Suspended, d.Consent = truthy(u.Guest), u.Erased, u.Suspended, Printable(u.Consent)
	}
	if v.Devices != nil {
		for _, s := range v.Devices.Devices {
			d.Sessions = append(d.Sessions, Session{ID: s.ID, Name: Printable(s.Name), IP: s.IP, Agent: Printable(s.Agent), LastSeen: msTime(s.LastSeen)})
		}
		slices.SortFunc(d.Sessions, func(a, b Session) int { return b.LastSeen.Compare(a.LastSeen) })
	}
	if v.Whois != nil {
		seen := map[string]IPSeen{}
		for _, dev := range v.Whois.Devices {
			for _, s := range dev.Sessions {
				for _, c := range s.Connections {
					if at := msTime(c.At); c.IP != "" && at.After(seen[c.IP].At) {
						seen[c.IP] = IPSeen{c.IP, Printable(c.Agent), at}
					}
				}
			}
		}
		for _, s := range seen {
			d.IPs = append(d.IPs, s)
		}
		slices.SortFunc(d.IPs, func(a, b IPSeen) int { return cmp.Or(b.At.Compare(a.At), strings.Compare(a.IP, b.IP)) })
	}
	if v.Rooms != nil {
		d.Rooms = v.Rooms.Joined
	}
	if v.DB != nil {
		d.Power = v.DB.Power
		if f := v.DB.First; len(f) == 3 {
			d.FirstRoom = f[0]
			if f[2] == "invite" && f[1] != id {
				d.InvitedBy = Printable(f[1])
			}
		}
	}
	if v.Media != nil {
		for _, m := range v.Media.Media {
			d.Uploads = append(d.Uploads, Upload{Printable(m.Name), Printable(m.Type), m.Length, msTime(m.Created)})
		}
	}
	if r := v.RateLimit; r != nil && (r.PerSecond != nil || r.Burst != nil) {
		d.RateLimit = fmt.Sprintf("%g a second, bursts of %d", cmp.Or(deref(r.PerSecond), 0), deref(r.Burst))
		if deref(r.PerSecond) == 0 && deref(r.Burst) == 0 {
			d.RateLimit = "none: unlimited"
		}
	}
	if v.Pushers != nil {
		for _, p := range v.Pushers.Pushers {
			d.Pushers = append(d.Pushers, Printable(cmp.Or(p.App, p.Kind)+" on "+cmp.Or(p.Device, "a device")))
		}
	}
	d.Reported = v.Sender.of(id, func(r Report) string { return r.Sender })
	d.ReportedBy = v.Reporter.of(id, func(r Report) string { return r.Reporter })
	return d, nil
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

// ReadRoomDetails fetches all there is to show about a room.
func ReadRoomDetails(ctx context.Context, c *config.Config, login *AdminLogin, id string) (*RoomDetails, error) {
	out, err := adminCall(ctx, c, login, map[string]any{"op": "room_details", "id": id, "server": c.Domain})
	if err != nil {
		return nil, err
	}
	return parseRoomDetails(out, id)
}

func parseRoomDetails(out []byte, id string) (*RoomDetails, error) {
	var v struct {
		Room *struct {
			Topic      string `json:"topic"`
			JoinRule   string `json:"join_rules"`
			History    string `json:"history_visibility"`
			Guests     string `json:"guest_access"`
			Version    string `json:"version"`
			Type       string `json:"room_type"`
			Encryption string `json:"encryption"`
			Public     bool   `json:"public"`
		}
		Inside struct {
			Changes  [][3]any
			Servers  map[string]int
			Power    map[string]int
			Children []string
			Parent   []string
		}
		Local   []string
		Reports *reportsJSON
		DB      *detailsDB
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return nil, fmt.Errorf("couldn't read the details: %w", err)
	}
	d := &RoomDetails{Extremities: -1, Messages: v.DB.activity(), Children: v.Inside.Children}
	if r := v.Room; r != nil {
		d.Topic, d.JoinRule, d.History, d.Guests = Printable(r.Topic), r.JoinRule, r.History, r.Guests
		d.Version, d.Type, d.Encryption, d.Directory = r.Version, r.Type, r.Encryption, r.Public
	}
	for _, c := range v.Inside.Changes {
		user, _ := c[0].(string)
		ms, _ := c[1].(string)
		ts, _ := c[2].(float64)
		d.Inside.Changes = append(d.Inside.Changes, MemberChange{Printable(user), ms, msTime(int64(ts))})
	}
	for name, n := range v.Inside.Servers {
		d.Inside.Servers = append(d.Inside.Servers, ServerCount{Printable(name), n})
	}
	for u, l := range v.Inside.Power {
		d.Inside.Power = append(d.Inside.Power, PowerLevel{Printable(u), l})
	}
	slices.SortFunc(d.Inside.Servers, func(a, b ServerCount) int { return cmp.Or(b.Members-a.Members, strings.Compare(a.Name, b.Name)) })
	slices.SortFunc(d.Inside.Power, func(a, b PowerLevel) int { return cmp.Or(b.Level-a.Level, strings.Compare(a.User, b.User)) })
	for _, m := range v.Local {
		d.Local = append(d.Local, Printable(m))
	}
	slices.Sort(d.Local)
	d.Parents = v.Inside.Parent
	if v.DB != nil {
		if v.DB.Extremities != nil {
			d.Extremities = *v.DB.Extremities
		}
		for _, p := range v.DB.Parents {
			if !slices.Contains(d.Parents, p) {
				d.Parents = append(d.Parents, p)
			}
		}
	}
	d.Reports = v.Reports.of(id, func(r Report) string { return r.Room })
	return d, nil
}
