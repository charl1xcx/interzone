// Package config holds the user's choices and turns them into the
// inventory files matrix-docker-ansible-deploy expects.
package config

import (
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"interzone/internal/catalog"
)

const (
	DefaultPlaybookGit    = "https://itsjustadream.g0th.ir/spantaleev/matrix-docker-ansible-deploy"
	DefaultRegistryPrefix = "mechatok.g0th.ir/"
	DefaultRolesGitBase   = "https://itsjustadream.g0th.ir/"
	UpstreamGitHub        = "https://github.com/"
)

type Target struct {
	Mode       string // "local" or "ssh"
	Host       string
	User       string
	Port       string
	SSHKey     string
	BecomePass string
}

type Sources struct {
	PlaybookGit string
	// RolesGitBase replaces https://github.com/ in requirements.yml so Ansible
	// roles come from the same in-country mirror as the playbook.
	RolesGitBase     string
	UseRegistry      bool
	RegistryPrefix   string
	DockerPackageURL string // mirror of https://download.docker.com/linux
	APTMirror        string // mirror for the server's distro packages
	PyPIIndex        string // used when ansible has to be installed locally
	Blackout         bool
	// IPFS fetches everything a deploy needs from interzone's IPFS swarm
	// instead of the sources above, which are kept but unused.
	IPFS bool `json:",omitempty"`
	// IPFSSeed is "yes" if the server keeps serving what it fetched to
	// others, "no" if not, "" until asked.
	IPFSSeed string `json:",omitempty"`
	// IPFSVersion is the newest index a deploy used; older ones are refused.
	IPFSVersion int64 `json:",omitempty"`
}

type SSL struct {
	Mode      string // "letsencrypt", "selfsigned", "custom", "server" (already on it), "none"
	ACMEEmail string
	CertPath  string
	KeyPath   string
}

type Config struct {
	Domain     string
	Homeserver string
	Target     Target
	Sources    Sources
	SSL        SSL
	IPv6       bool
	Federation bool
	// FederateOnly, when set, are the only servers federated with;
	// FederateNever are never federated with (not on Synapse).
	FederateOnly, FederateNever []string

	Components map[string]bool
	Values     map[string]string
	// Preset is the ID of the preset the stack was last started from.
	Preset string `json:",omitempty"`

	AdminUser     string
	AdminPassword string
	// AdminToken is the Synapse session interzone's user admin reuses, so
	// it doesn't log in (and hit the login rate limit) for every change.
	AdminToken string
	// APIToken is an admin's access token, pasted in Users, for reaching
	// the homeserver's admin API over HTTPS instead of through SSH.
	APIToken string `json:",omitempty"`
	// APIOnly marks a server interzone doesn't deploy: it's managed only
	// through its admin API (or admin room) at APIBase, with APIToken, and
	// never over SSH.
	APIOnly bool `json:",omitempty"`
	// AdminVia is how each Manage tab (Users, Rooms, Federations, Reports)
	// reaches Synapse: "api" (its public admin API with APIToken) or "ssh"
	// (the playbook's inventory); unset picks the API when it's set up.
	AdminVia map[string]string `json:",omitempty"`
	APIBase  string            `json:",omitempty"`
	// CloseRegistration turns off the open registration Conduit, Continuwuity
	// and Tuwunel need for creating the first account.
	CloseRegistration bool
	// Signup lets anyone with SignupToken create an account through MAS,
	// without an email address. It's off unless a preset or Manage turns
	// it on; the token is made on the server by each install.
	Signup      bool   `json:",omitempty"`
	SignupToken string `json:",omitempty"`

	GenericSecret    string
	PostgresPassword string

	ExtraYAML string
	// Overrides holds role variables changed on the Tuning screen, as raw
	// YAML values keyed by variable name.
	Overrides   map[string]string
	PlaybookDir string

	Backups BackupSchedule
	Alerts  Alerts
	// KeepLess has the server keep as little as it can about who used it
	// and when (KeepLessVars); MessageLifetime, such as "30d", also
	// deletes messages older than that.
	KeepLess        bool   `json:",omitempty"`
	MessageLifetime string `json:",omitempty"`
	// BuddyRepo, when set, is a friend's server that each scheduled
	// backup also goes to, encrypted with BuddyKey, which only this config
	// holds: the invite the friend sent, rest:https://name:password@host/….
	BuddyRepo string `json:",omitempty"`
	BuddyKey  string `json:",omitempty"`
	// BuddyGuests are the friends whose backups this server keeps (name to
	// password), in BuddySpace GB at most, all together.
	BuddyGuests map[string]string `json:",omitempty"`
	BuddySpace  int               `json:",omitempty"`
	// PinnedCommit holds the playbook at this commit after a rollback, until
	// the next update.
	PinnedCommit string
	// Deployed is what the server was installed or imported as; Locked
	// keeps the setup from changing it.
	Deployed *Deployed `json:",omitempty"`
}

// Alerts configures the checks the server runs on itself, sending a
// message when something breaks and when it's fine again.
type Alerts struct {
	Enabled bool
	URL     string // where messages are POSTed
	JSON    bool   // {"text": …} for webhooks (Hookshot, Slack, Discord), else plain text (ntfy)
	Every   string // systemd OnCalendar, e.g. "*:0/5"
	// Matrix, when set, posts to Room on Homeserver as the account Token
	// belongs to, instead of to URL.
	Matrix     bool   `json:",omitempty"`
	Homeserver string `json:",omitempty"` // e.g. https://matrix.example.org
	Room       string `json:",omitempty"` // !id:server or #alias:server
	Token      string `json:",omitempty"`
	// NoTraffic turns off the alerts about requests (Synapse only).
	NoTraffic bool `json:",omitempty"`
	// NoAbuse turns off the alerts about sign-up bursts, invite spam and
	// join floods (Synapse only).
	NoAbuse bool `json:",omitempty"`
	// Report is "weekly" (also when empty), "daily" or "off".
	Report string `json:",omitempty"`
}

// ReportEvery is how often a report is sent: weekly, daily or off.
func (a Alerts) ReportEvery() string {
	if a.Report == "" {
		return "weekly"
	}
	return a.Report
}

// BackupSchedule configures the database backups the server makes itself.
type BackupSchedule struct {
	Enabled bool
	When    string // systemd OnCalendar, e.g. "daily" or "*-*-* 03:30"
	Keep    int    // dumps kept on the server
}

func Dir() string {
	if d, err := os.UserConfigDir(); err == nil {
		return filepath.Join(d, "interzone")
	}
	return ".interzone"
}

// Path is where the wizard keeps the active server's answers.
func Path() string { return ProfilePath(Active()) }

func Default() *Config {
	c := &Config{
		Homeserver: "synapse",
		Target:     Target{Mode: "local", User: "root", Port: "22"},
		Sources: Sources{
			PlaybookGit:    DefaultPlaybookGit,
			RolesGitBase:   DefaultRolesGitBase,
			UseRegistry:    true,
			RegistryPrefix: DefaultRegistryPrefix,
		},
		SSL:              SSL{Mode: "letsencrypt"},
		Federation:       true,
		Components:       map[string]bool{},
		Values:           map[string]string{},
		Overrides:        map[string]string{},
		Backups:          BackupSchedule{When: "daily", Keep: 7},
		AdminUser:        "admin",
		AdminPassword:    RandomPassword(20),
		GenericSecret:    RandomPassword(64),
		PostgresPassword: RandomPassword(48),
		PlaybookDir:      filepath.Join(DataDir(), "matrix-docker-ansible-deploy"),
	}
	for _, comp := range catalog.Components {
		if comp.DefaultOn && !comp.StartOff {
			c.Components[comp.ID] = true
		}
	}
	return c
}

// Fresh is Default for a server being set up from scratch: Synapse with
// the Matrix Authentication Service, which the wizard turns on unless it's
// unticked. Default itself stays without it, as saved answers are read on
// top of it.
func Fresh() *Config {
	c := Default()
	c.Components["mas"] = true
	return c
}

// Clone is a copy that shares no maps or slices with c, for work in the
// background while c is still being edited.
func (c *Config) Clone() *Config {
	cp := *c
	cp.Components, cp.Values, cp.Overrides = maps.Clone(c.Components), maps.Clone(c.Values), maps.Clone(c.Overrides)
	cp.FederateOnly, cp.FederateNever = slices.Clone(c.FederateOnly), slices.Clone(c.FederateNever)
	if c.Deployed != nil {
		d := *c.Deployed
		cp.Deployed = &d
	}
	return &cp
}

// Load returns the saved configuration, or fresh answers on first run.
// A file that can't be parsed is moved aside to <file>.broken-<time>
// first, so its secrets aren't overwritten by the fresh ones on the next
// save.
func Load() (*Config, bool) {
	c, err := LoadFile(Path())
	if err != nil {
		var se *json.SyntaxError
		var te *json.UnmarshalTypeError
		if errors.As(err, &se) || errors.As(err, &te) || errors.Is(err, io.ErrUnexpectedEOF) {
			_ = os.Rename(Path(), Path()+".broken-"+time.Now().Format("20060102-150405"))
		}
		return Fresh(), false
	}
	return c, true
}

// LoadFile reads a configuration file written by Save or SaveFile.
func LoadFile(file string) (*Config, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	c := Default()
	// Unmarshal adds to a map: one left out of the saved list would come back on.
	defaults := c.Components
	c.Components = nil
	if err := json.Unmarshal(b, c); err != nil {
		return nil, err
	}
	if c.Components == nil {
		c.Components = defaults
	}
	if c.Values == nil {
		c.Values = map[string]string{}
	}
	if c.Overrides == nil {
		c.Overrides = map[string]string{}
	}
	c.RenameOld(c.PlaybookDir)
	return c, nil
}

// Save writes the configuration with owner-only permissions since it holds secrets.
func (c *Config) Save() error { return c.SaveFile(Path()) }

func (c *Config) SaveFile(file string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return WriteSecret(file, b)
}

// Installed reports whether a previous run wrote this server's inventory.
func (c *Config) Installed() bool {
	if c.Domain == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(c.PlaybookDir, "inventory", "host_vars", c.HostName(), "vars.yml"))
	return err == nil
}

// RegistrationOpen reports whether the homeserver currently lets anyone
// with the token (or anyone at all, for Conduit) create an account.
func (c *Config) RegistrationOpen() bool {
	switch c.Homeserver {
	case "conduit", "continuwuity", "tuwunel":
		return !c.CloseRegistration
	case "synapse":
		return c.Signup && c.UsesMAS()
	}
	return false
}

// FederationPort is where other servers reach this one. Conduit and its
// forks serve federation on 443 next to the client API.
func (c *Config) FederationPort() string {
	switch c.Homeserver {
	case "conduit", "continuwuity", "tuwunel":
		return "443"
	}
	return "8448"
}

// UsesMAS reports whether the server's accounts live in MAS: ticked, or
// turned on in Fine-tune.
func (c *Config) UsesMAS() bool {
	return c.Homeserver == "synapse" && (c.Components["mas"] || c.Overrides["matrix_authentication_service_enabled"] == "true")
}

// Enabled reports whether a component is active for the chosen homeserver.
func (c *Config) Enabled(comp catalog.Component) bool {
	if !comp.Supports(c.Homeserver) {
		return false
	}
	return c.Components[comp.ID]
}

// FillGenerated creates secrets for enabled components that still lack them.
func (c *Config) FillGenerated() {
	if c.Signup && c.SignupToken == "" {
		c.SignupToken = RandomPassword(20)
	}
	for _, comp := range catalog.Components {
		if !c.Enabled(comp) {
			continue
		}
		for _, f := range comp.Fields {
			if _, ok := c.Values[f.Var]; ok {
				continue
			}
			switch f.Kind {
			case catalog.Secret:
				c.Values[f.Var] = RandomPassword(32)
			case catalog.Hex64:
				c.Values[f.Var] = RandomHex(32)
			default:
				c.Values[f.Var] = f.Default
			}
		}
	}
}

var hostname = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z0-9-]*[a-z]$`)

// ValidHost reports whether h is a plain lowercase hostname like chat.example.com.
func ValidHost(h string) bool { return len(h) <= 253 && hostname.MatchString(h) }

// Missing lists required fields that are still empty, as "Component: Field".
func (c *Config) Missing() []string {
	var out []string
	if c.Domain == "" {
		out = append(out, "Server: base domain")
	} else if !ValidHost(c.Domain) {
		// It becomes paths in the inventory, so nothing but a hostname.
		out = append(out, "Server: base domain "+c.Domain+" isn't a hostname like example.com")
	}
	if c.Target.Mode == "ssh" && c.Target.Host == "" {
		out = append(out, "Server: SSH host")
	}
	// Ansible runs every value through Jinja: "{{" or "{%" fails the
	// deploy, and "{#…#}" quietly drops part of the password.
	for _, p := range [][2]string{{"Server: sudo password", c.Target.BecomePass}, {"Admin: password", c.AdminPassword}} {
		if strings.Contains(p[1], "{{") || strings.Contains(p[1], "{%") || strings.Contains(p[1], "{#") {
			out = append(out, p[0]+" can't contain {{, {% or {#")
		}
	}
	if c.Sources.IPFS && c.Sources.IPFSSeed == "" {
		out = append(out, "Server: whether to share what IPFS downloads")
	}
	if c.SSL.Mode == "custom" && (c.SSL.CertPath == "" || c.SSL.KeyPath == "") {
		out = append(out, "Server: certificate and key paths")
	}
	for _, comp := range catalog.Components {
		if !c.Enabled(comp) {
			continue
		}
		// The playbook refuses Synapse's password providers once MAS does the logins.
		if c.UsesMAS() && (comp.ID == "rest-auth" || comp.ID == "shared-secret-auth" || comp.ID == "ldap-auth" || comp.ID == "corporal") {
			out = append(out, comp.Name+": doesn't work with MAS logins; untick one")
		}
		if h := c.Values[comp.HostVar()]; h != "" && !ValidHost(h) {
			out = append(out, comp.Name+": address "+h+" isn't a hostname")
		}
		for _, f := range comp.Fields {
			if f.ShowIf != "" && c.Values[f.ShowIf] != "true" {
				continue
			}
			if f.Required && c.Values[f.Var] == "" {
				out = append(out, comp.Name+": "+f.Label)
			} else if f.Kind == catalog.YAML && c.Values[f.Var] != "" {
				if err := yaml.Unmarshal([]byte(c.Values[f.Var]), new(any)); err != nil {
					out = append(out, comp.Name+": "+f.Label+" isn't valid YAML ("+yamlError(err)+")")
				}
			}
		}
	}
	for _, k := range slices.Sorted(maps.Keys(c.Overrides)) {
		if err := yaml.Unmarshal([]byte(c.Overrides[k]), new(any)); err != nil {
			out = append(out, "Fine-tune: "+k+" isn't valid YAML ("+yamlError(err)+")")
		}
	}
	if extra := strings.TrimSpace(c.ExtraYAML); extra != "" {
		var m map[string]any
		if err := yaml.Unmarshal([]byte(extra), &m); err != nil {
			out = append(out, "Components: extra vars.yml lines aren't valid YAML ("+yamlError(err)+")")
		}
	}
	return out
}

// yamlError shortens yaml.v3's messages, e.g. "line 2: could not find expected ':'".
func yamlError(err error) string {
	if _, ok := err.(*yaml.TypeError); ok {
		return "expected lines like key: value"
	}
	return strings.TrimPrefix(err.Error(), "yaml: ")
}
