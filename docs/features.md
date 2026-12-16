# Features

The short list is in the [README](../README.md).

- **Any homeserver:** Synapse, Continuwuity, Tuwunel, Conduit or Dendrite.
  Synapse-only components are greyed out for the others, and Element Call
  and Matrix RTC for all but Synapse and Tuwunel (their JWT service needs
  homeserver features the others lack). Conduit,
  Continuwuity and Tuwunel federate over 443, so port 8448 stays closed.
  Continuwuity and Tuwunel have their own OAuth login and sign-up page,
  which apps like Element X use.
- **Everything MDAD offers:** 63 components across clients, auth, storage,
  bridges, bots, monitoring, backups and calls, with search (`/`).
  Required settings are asked for; secrets are generated. Components with
  their own address (Element at `element.<domain>`, Grafana at
  `stats.<domain>`, …) can be moved to any hostname under Addresses on the
  Settings step.
- **MAS with Synapse:** a new Synapse server gets the Matrix
  Authentication Service (OAuth 2.0/OIDC logins, which Element X needs),
  in the presets too. Untick it on Components to keep Synapse's own
  logins. Servers that are already installed keep what they have, since
  moving existing accounts to MAS is a migration of its own.
- **Who to federate with**, on the Server step: only the servers you
  list (Synapse's `federation_domain_whitelist`), and on Continuwuity and
  Tuwunel also servers never to federate with.
- **Presets** to start from on the Homeserver step: Minimal chat (Synapse,
  MAS, Element and Sable), Friends & family (adds Element Call and
  Ketesa), Bridge hub (Telegram, WhatsApp, Signal and Discord with double
  puppeting and encryption), Public community (sign-up with a token through MAS, Element, Cinny
  and Sable, Draupnir, antispam, monitoring) and Lightweight (Tuwunel,
  Cinny and Sable). None sends email: tick the Exim relay on Components
  if you want it. Picking one sets the homeserver and ticks exactly its components;
  settings you already typed in are kept. `s` there or `p` on Components
  saves the current homeserver and components as your own preset (no
  settings or secrets), and saving under an existing name changes that
  preset; `d` deletes one of yours or puts a built-in one back. Your
  presets live in `~/.config/interzone/presets.json`, shared by all your
  servers.
- **Blackout-ready.** Each source can be redirected:

  | What | Default | How it's used |
  |---|---|---|
  | Playbook git | `https://itsjustadream.g0th.ir/spantaleev/matrix-docker-ansible-deploy` | `git clone` / `git pull` |
  | Ansible roles git | `https://itsjustadream.g0th.ir/` | `github.com` URLs in `requirements.yml` are rewritten with git `insteadOf`, so the playbook stays unmodified |
  | Container images | `mechatok.g0th.ir/` | `matrix_container_global_registry_prefix_override` (every image, from every registry) |
  | Docker Engine packages | `https://infamous.g0th.ir/docker` (blackout mode) | `docker_repo_url`; on RHEL-family servers interzone writes `docker-ce.repo` itself, since Docker's own file always names download.docker.com |
  | OS packages | `https://infamous.g0th.ir` (blackout mode) | The server's APT, dnf or pacman sources are pointed at the mirror before install (with backups), for each repository the mirror actually carries |
  | PyPI | `https://infamous.g0th.ir/pypi/simple` (blackout mode) | Installs Ansible into a private venv if it's missing |

  `ctrl+t` on the Server screen tests every source. Mirrors are checked
  for content, not just reachability: OS mirrors must have security or
  update indexes less than two weeks old (a month for AlmaLinux, Rocky and
  CentOS Stream), Docker mirrors their repository indexes, and PyPI
  mirrors must list `ansible-core`.

  **Blackout mode picks its mirrors.** Choosing blackout on the Server step
  points every source at the defaults above. A deploy then reads the
  server's distro, release and architecture and checks the mirrors against
  them: PyPI before Ansible is installed, the container registry against
  every image the enabled services use, the OS and Docker package mirrors
  against the server's release. Wherever the chosen mirror falls short,
  interzone switches to the first known mirror that has everything, says so
  in the log and saves it on the Server step.

  **IPFS: from interzone's swarm.** The third network situation on the
  Server step fetches everything (playbook, roles, OS and Docker packages,
  PyPI and every container image) from other servers in interzone's
  private IPFS swarm, so a server can be set up or upgraded while the
  mirrors above are unreachable, as long as it can reach one peer that has
  the files. Before the deploy, interzone installs the IPFS daemon (kubo)
  on the server as the `interzone-ipfs` service, joins the swarm, finds
  the newest publish and checks its signature, then serves its images as
  a local registry on the server. Everything the run downloads goes through
  the server's own IPFS gateway (an SSH forward reaches it from your
  computer), and the playbook is held at the publish's commit, so the roles
  match the images.

  The Server step asks whether to **share** what the server downloaded with
  other servers, with no answer preselected. Sharing keeps the daemon
  running after the deploy and listening on TCP 4001 (open it in your
  firewall), and lets the swarm's members see that the server holds Matrix
  software. Without sharing, the daemon stops after each run.

  **Hosting without a homeserver.** Anyone can help the swarm: **Host** in
  the menu sets up this machine or a server over SSH (Linux with systemd,
  x86 or ARM) to keep the newest publish and share it: any mix of the
  container images (about 12 GB), the OS, Docker and Python packages
  (3.7 GB), the playbook and roles in git (50 MB) and interzone and IPFS
  themselves (230 MB). An hourly timer on that machine fetches each new
  signed publish and lets the old one go; interzone doesn't need to keep
  running. While it hosts, the Host screen shows its peers, download
  progress per part, traffic, what it gave the swarm, disk use and updates. It listens on TCP 4001 and
  shows the swarm that it holds Matrix software, like a sharing server.
  On the Host screen, with the machine's details in the form, `ctrl+x`
  stops sharing (it stays off after a reboot; enter starts it again) and
  `ctrl+d` removes the node and everything it downloaded. By hand:
  `systemctl disable --now interzone-ipfs-follow.timer interzone-ipfs`.

  Below the numbers, when the window is tall enough, a map of Iran shows
  the node and each peer it's connected to, placed by IP address without
  going online (Iranian addresses at their town, others on the map's edge
  toward their country), with pulses running along each link as data moves
  in or out. The node only knows its own links: the dotted lines between
  peers are a guess. A machine that runs
  [interzone-mirror](https://itsjustadream.g0th.ir/vvvomit/interzone-mirror)'s
  IPFS node needs no setting up, so on that machine Host is a big map
  instead: provinces, cities, smaller towns and seas, rivers and Lake
  Urmia, the Zagros and Alborz drawn as scattered peaks, the Kavir and Lut deserts' sand (Natural
  Earth's 1:10m, built offline by `scripts/geo/relief.py`; the big maps on
  Federations and Live show it too), sonar pings spreading from the node,
  comets along the links, and a ripple wherever a peer comes (mint) or goes
  (red). Beside it are the node's numbers, each peer's town, network
  (TCI, MCI, Irancell…), latency and traffic, and who came and went. `s`
  shows the form, to host on another server, and esc returns to the map.
  Places come from the address, and DB-IP puts a provider it can't place
  at its head office, often Tehran; interzone moves such ranges of
  regional providers to their province, and `l` sets the node's town by
  hand (enter with nothing typed goes back to the address's). `l` on
  Federations and Live does the same for the Matrix server, one place
  for both maps, kept for each server. A town in Iran or, for a node or
  server abroad, a country (its names built by `scripts/geo/names`).
  The big maps here, on Federations and on Live have five radar effects,
  each switched with its number and remembered: `1` a thin beam turning
  steadily, once every 10 seconds, lighting what it passes, `2` a sonar
  ring gliding out every 6 seconds, `3` brackets closing onto new and
  busy contacts with a ripple where they appear, `4` faint range rings, `5` rings as far as a reply takes about 50, 100
  and 200 ms (a guess from distance, at light's speed in fibre).
  A link carrying a storm of requests throws sparks off its comets, and
  a storm cloud rains over a country when sending to all its servers, or
  two or more of them, fails.
  The beam leaves a phosphor afterglow, and what it lit stays lit a
  while. Besides those: the world map shades the half of the Earth where
  it's night now (dusk faintly amber, the day side a little brighter), and
  servers on the night side glow warmer; links bow like flight paths (gently, close up); this server's
  beacon beats out in rings, faster the busier it is; a link to a server
  that sending fails to flickers with lightning, and its marker smoulders
  like an ember. On Federations, `F` (or a click on the selected server again) holds it
  in focus: its link bright, the rest dimmed, and `x` draws the links
  along the world's undersea cables instead of arcs: every cable faint,
  and each server's likeliest way there lit, out of Iran over land
  (Turkey, Armenia, Azerbaijan, Iraq, Turkmenistan, Afghanistan,
  Pakistan, dashed, as those fibres are guessed) or from its Gulf
  landings. No one can know the way traffic really takes; this is the
  shortest over the cables (TeleGeography's map, built offline by
  `scripts/geo/cables.py`). The card says how long that way is and which
  cables it takes; `K` cuts the first of them, drawn red, and says how
  much longer the way around is, then the next, until none are left and
  `K` mends them all. `T` plays the last week in 20 seconds, each server
  appearing on the map when it was first seen, a clock in the corner.
  During a replay the map
  shows its time in the corner, and a click on the timeline goes there.
  Only `3` is on until they're switched, to keep the map calm. `+` and
  `-` zoom any of these maps in on this server and back out, and a click
  on a country on Federations' map shows only its servers (again, all). Everything that moves in interzone, these
  included, moves on Harmonica springs: it starts and comes to rest
  smoothly, without wobbling. On each of these maps `m` steps the
  layout, remembered per screen, from auto (the list beside the map when
  there's room, below the world map) to the list always beside it and
  the map always on top; `f` shows the map alone on the whole terminal,
  with no menu, list or keys, and `f` or esc brings them back. `w` switches each of them, and
  remembers it, between Iran's map and the whole world's (from 75°N to
  56°S, Natural Earth's 1:110m countries): there servers and people abroad
  sit in their country's middle, Iran's still in their town, and links
  bow like flight paths, the comets following them; being wide, the world
  goes above the list rather than beside it. Land is an even, soft fill
  with a brighter coast, and only Iran's border is drawn; on Iran's map
  the fill is sparser and only Iran has one, its neighbours just their
  coast. A quiet link is
  a faint thread; a busy one is brighter and up to three dots thick, with
  an arrowhead showing which way its traffic mostly goes (mint toward
  this server, pink away from it, both when it's even). Markers grow
  (`•` `●` `◉`) with a server's users on Federations and a person's
  requests on Live, a halo breathes around the busy ones, and the
  countries (on the world map) or Iran's provinces they're in are tinted,
  deeper the more there are.
  interzone won't set up a second node there: Host refuses, and an IPFS
  deploy to it uses the mirror's node.

  The swarm is private: its key ships with interzone, which keeps the
  public IPFS network out but isn't a secret. Its entry node is at
  infamous.g0th.ir (TCP 4001, or WebSocket on yeule.g0th.ir:443). The
  IPFS daemon comes from interzone's mirror, GitHub or an offline bundle.

  The defaults point at infamous.g0th.ir, an
  [interzone-mirror](https://itsjustadream.g0th.ir/vvvomit/interzone-mirror)
  that carries what interzone and the playbook install on Debian, Ubuntu
  (x86 and ARM), Raspberry Pi OS and Arch. On RHEL-family and Fedora servers
  the deploy switches to one of the public mirrors below. The OS package
  step handles each family the playbook supports:

  | Server | OS packages | Docker | In-country mirror? |
  |---|---|---|---|
  | Debian | `/debian`, `/debian-security` | from the Docker mirror | ✓ |
  | Ubuntu (x86) | `/ubuntu` | from the Docker mirror | ✓ |
  | Ubuntu (ARM) | `/ubuntu-ports` | from the Docker mirror | interzone-mirror only |
  | Raspberry Pi OS 32-bit | `/raspbian` | from the Docker mirror | interzone-mirror only |
  | AlmaLinux | `/almalinux`, `/epel` | `centos` on the Docker mirror | ✓ |
  | Rocky Linux | `/rocky`, `/epel` | `centos` on the Docker mirror | none known for Rocky; EPEL ✓ |
  | CentOS Stream | `/centos-stream`, `/epel` | `centos` on the Docker mirror | none known for CentOS; EPEL ✓ |
  | Fedora | `/fedora/linux` | `fedora` on the Docker mirror | none known |
  | Arch Linux | `/archlinux` (first in pacman's mirror list) | from Arch's own repositories | ✓ |
  | RHEL | can't be mirrored (Red Hat's CDN) | `rhel` on the Docker mirror | – |

  Repositories the mirror doesn't carry keep their original sources and
  are reported as warnings; on dnf, unreachable repositories are skipped
  instead of failing the run.

  Known mirrors in Iran (all checked October 2026); `interzone mirrors`
  re-tests them:

  | What | Mirror | Carries |
  |---|---|---|
  | All three | infamous.g0th.ir (default), `/docker`, `/pypi/simple` | Ubuntu, Ubuntu ARM, Debian, Raspbian, Arch; Docker for Debian, Ubuntu, Raspbian |
  | OS packages | mirror.hostbaran.com | Ubuntu, Debian, AlmaLinux, EPEL, Arch |
  | | repo.abrha.net | Ubuntu, Debian, AlmaLinux, EPEL |
  | | mirror.arvancloud.ir | Ubuntu, Debian, Arch |
  | | mirror.iranserver.com | Ubuntu, Debian, AlmaLinux |
  | | mirror.mobinhost.com | Ubuntu, Debian, EPEL, Arch |
  | | mirror.famaserver.com | Ubuntu, AlmaLinux, EPEL, Arch |
  | Docker Engine | mirror.cdn.ir/repository/docker/linux | Debian, Ubuntu, Raspbian, CentOS/Alma/Rocky, RHEL, Fedora |
  | | repo.abrha.net/docker | Debian, Ubuntu |
  | PyPI | package-mirror.liara.ir/repository/pypi/simple, pypi.iranserver.com/repository/pypi/simple, mirror-pypi.runflare.com/simple, mirror.abrha.net/repository/pypi/simple, mirror2.chabokan.net/pypi/simple | |

  Tests:

  ```sh
  # every known mirror still carries what it should
  INTERZONE_MIRROR_TESTS=1 go test ./internal/deploy -run KnownMirrors -v
  # the OS package step against Debian, Ubuntu, AlmaLinux 9/10, Rocky,
  # CentOS Stream, Fedora and Arch containers (needs Docker and Ansible)
  INTERZONE_CONTAINER_TESTS=1 go test ./internal/deploy -run PlayContainers -v -timeout 30m
  ```
- **Checks before it touches anything.** The Review screen estimates the
  memory and disk what you've turned on needs (rough numbers for a small
  server, before media), logs into the server and checks root access, OS,
  CPU, Python, memory and disk against that estimate, and ports
  80/443 (and 8448 for Synapse and Dendrite), then resolves every DNS record the setup needs and compares
  it with the server's addresses; `z` shows the records to create as
  zone-file lines to paste into your DNS provider. It also lists the ports a firewall in
  front of the server (your provider's, or a router) has to let in for the
  components you've turned on: web and federation, Coturn, LiveKit for
  Element Call and Matrix RTC, Jitsi and Postmoogle, with the port numbers
  your settings and extra vars give (`interzone check` prints them too).
  It then connects to every TCP port from where interzone runs and says
  which get through and which a firewall seems to drop (UDP can't be
  tested this way), and once the server is installed it checks federation
  the way a federation tester does: `/.well-known/matrix/server`, then the
  server's signing keys over a trusted certificate. It looks at the
  server as apps do too: `/.well-known/matrix/client` (with the CORS
  header web apps need) and the client API it points to, and whether
  Element X will work: sliding sync, OAuth 2.0 logins through MAS, and a
  call server in the well-known when Matrix RTC is on. Each stage's results
  show up as it finishes, with the stage running and for how long; `c`
  stops them. Once you've deployed, it shows what
  changes in `vars.yml` since the last successful deploy (`x` switches to
  the whole file).
- **A run's line of stations.** Under the progress bar, every step of a
  run is a stop on a line, the track solid as far as it's come and a car
  rolling in to the step running, ✗ where one failed.
- **How long it usually takes here.** Beside the elapsed time, a run says
  how long that kind of run usually takes on this server (the middle of
  its last five good ones) and about how long is left, or that it's taking
  longer than usual.
- **Checks after deploying.** The playbook's self-check runs at the end and
  lists which services answer and which don't.
- **Checks images before installing.** The install asks the playbook which
  container images the enabled services use and checks each one in its
  registry (or your mirror) for the server's CPU, so a missing image is
  reported up front instead of halfway through.
- **Mirrors:** its own section of the menu checks that everything a
  deploy downloads is there: the playbook and every role it pins, at that
  version, on the roles mirror; the registry and package mirrors in use
  and every known mirror; and every container image the playbook can
  deploy, for the server's architecture (once it's installed), with the
  ones your enabled services need listed apart from the rest. `m` on
  Welcome opens it.
- **Right-to-left text:** Persian, Arabic and Hebrew names, rooms and
  messages are shown in reading order, with Arabic letters joined, on
  terminals that only draw left to right, like Ghostty. kitty orders it
  itself, so there interzone leaves it be. If letters come out reversed or
  apart on another terminal, run with `INTERZONE_BIDI=terminal`;
  `INTERZONE_BIDI=interzone` makes interzone order it anyway.
- **Servers set up some other way:** `a` on Servers adds a homeserver
  interzone didn't deploy, by its address and a server admin's access
  token. interzone asks it who the token is and what it runs (Synapse,
  Tuwunel, Continuwuity or Conduit; you pick when it can't tell), then
  manages its users, rooms, federation and reports through its admin API,
  or its admin room on Continuwuity and Conduit. It never logs into that
  machine or deploys anything, so Setup and everything needing SSH (media,
  the live map, the database, backups, updates) are left out.
- **Test:** another section of the menu tests any Matrix servers, yours
  or not: type one or more names (or user IDs, or URLs) and each is
  looked at from this computer as other servers and apps see it:
  `/.well-known/matrix/server` and `/client` (and its CORS header), SRV
  records, the signing keys and which homeserver software and version
  answer, the client API and its spec versions, ways to log in,
  `/.well-known/matrix/support` (each contact the owner lists, by role,
  with their Matrix ID and email, and the support page), and what Element
  X needs (sliding sync, OAuth 2.0 logins, a call server). It also checks the way there: each
  name's addresses and whether Iran's filter answers for them
  (10.10.34.x), where each server is (a town and network in Iran, else a
  country), whether IPv4 and IPv6 both connect, and how long the name,
  connection, TLS and answer take. Each certificate shows its issuer, days
  left and TLS version, with a warning if TLS 1.0/1.1 still work, and
  whether HSTS is sent. And the server itself: whether sign-ups are
  closed, need a token, email or captcha, or are open to anyone; how many
  public rooms it lists; spaces, threads and authenticated media; and
  whether its software is older than what the playbook installs now.
  `ctrl+o` copies the results (and saves them to `test-results.txt` in
  the config folder) to paste into a support chat; `ctrl+r` tests again
  every 30 seconds while you fix something.
- **Manage an existing server:** update, run the self-check, restart, add
  users (Synapse/Dendrite), or many at once from a CSV file
  (`username[,password][,admin]` a line; missing passwords are generated
  and all are saved beside it as `…-passwords.csv`, owner-only), open or
  close registration (Conduit,
  Continuwuity, Tuwunel, and Synapse with MAS, where anyone with the
  sign-up token can join without an email address), back up the Postgres database to this computer, and follow any
  service's log live. Every action has a one-letter shortcut on Manage
  (`u` update, `r` restart, `d` dashboard, `l` logs, `b` back up …; `?`
  lists them all); the ones that change the server right away want the
  letter twice. Above them, a card says **what happened since you were
  last here** (the first visit of each run): new people and reports
  (Synapse, from the admin account Users signs in as), runs and changes
  that failed; and **what needs a look now**: the server not answering,
  a certificate expiring within three weeks, the disk filling within a
  month, rooms needing care, a burst of sign-ups (ten or more in a day,
  three times the usual). `Z` **snoozes** a problem for an hour, a day,
  or until it changes (a certificate expiring becoming expired, a
  different error); snoozed, it leaves the card, and the header and the
  terminal's title stop shouting about it. `0` wakes it. On **Update**
  and **Restart**, `W` runs it at the quiet hour instead (the hour with
  the fewest requests, once Trends has read them, else 04:00), counting
  down on the status line; `ctrl+z` calls it off, and switching servers
  or quitting does too: interzone has to be left open. The card greets
  by the time of day, and with nothing to tell says so in one quiet line.
  Under it, **this week** in a line: new people, rooms active, messages
  a day as a sparkline (once Trends has read them), changes made and
  runs that failed, all from what interzone already read. When the
  screen has room below the actions, **Lately** charts two weeks of
  messages beside the last changes made. On a wide terminal, the right
  side shows what interzone last read: the host (memory, disks, services
  running, the next certificate to renew, from the Dashboard's last
  look), the people and rooms, the servers federated with and how many
  fail, and the latest backup, with Lately below them.
  Milestones get one line in the status bar, once each and gone at the
  next key: the first deploy and the tenth, the first clean update, the
  100th and 1000th person, a year online; Overview keeps them on a
  shelf, those reached lit and named, the rest faint. On the server's birthday (the
  day of its first deploy, each year after) Overview says how old it is,
  how many people are on it and its busiest room this week, and the
  header turns candle-coloured; in December it's frosty instead. On
  Nowruz's thirteen days and Sizdah Bedar it's green and wishes a happy
  new year, and on Yalda's night it's pomegranate red. The rest
  of the year the header follows the light: rose at dawn, amber at dusk,
  blue at night. Left alone for 15 seconds, the header's colours drift
  slowly along its name, and a key stops them (`INTERZONE_MOTION=off`
  keeps them still). At the start a boot screen shows for about a second
  what's being read (the config, the server, its health), and a key goes
  straight in; calm and `INTERZONE_MOTION=off` skip it. Beside the server's health in the header is its
  sky: ☀ (☾ at night) while it answers quickly, ☁ when it's slow or its
  certificate ends within a week, ☂ while it's down or overloaded, ↯ when
  a service has just died. **The weather** reaches the whole app: a clear
  sky draws nothing, but while the server doesn't answer, or its CPU or
  memory is over 90%, rain falls in the empty space between the panels
  (never over text, nor while you type), and a service dying brings
  lightning for a few seconds. Services, CPU and memory are known from the
  Dashboard's or the City's last reading, for 10 minutes; whether the
  server answers is checked every minute. `ctrl+a` stills it, and snoozing
  the server being down stops its rain. **The server's seal** is a wax
  seal made from its domain, the same on every computer, on Welcome,
  Backups and the invite cards. For 10 minutes
  after the Dashboard has read the host, the header also shows its CPU,
  memory and fullest disk as a tick each and a face: ◡‿◡ while all are
  under 75%, •_• above, ×_× at 90%. A theme
  chosen with `--theme` keeps its own colours, and `--plain` has none of
  this. Also:
  - **Sign-up tokens** (Synapse with MAS, `t`): every registration token
    with how many accounts it has made, when it was last used and when it
    runs out. Make new ones limited to some uses or days, and revoke or
    restore them. `i` makes a token for one person (one sign-up, for a
    week) and shows its QR at once. `Q` shows the selected token's invite in the terminal,
    the printable card's steps beside a QR code a phone scans to install
    an app from the mirror, to show someone sitting next to you. The code
    is **holographic**: its colours shift across it like foil and slowly
    shimmer. `c` picks the colours (opal, aurora, vaporwave, prism and
    chrome glow on black; oil slick, sunset foil and mermaid are ink on
    pearl), `s` the modules' shape (square, dots, rounded, diamond; the
    corner finders stay solid; a short window draws squares), and `l` puts
    the domain's initial in the middle, with the code's strongest error
    correction to make up for it. The choice is kept. `p` saves the
    whole card as a PNG, 512 to 4096 pixels wide or any width from 256 to
    8192, in the home folder. Every style decodes; the glowing ones are
    light on dark, which phone cameras read but some older scanner apps
    don't.
  - **Update preview:** the playbook's new `CHANGELOG.md` entries, the
    new commits and the component versions they change, before installing
    anything. Entries about your homeserver or a component you've turned
    on come first, marked, with their first paragraph. `d` there is a
    dry run: the newest playbook is checked out beside yours (yours isn't
    touched), its roles fetched, and the update run in Ansible's check
    mode, which lists the tasks that would change something on the server
    without changing it. The playbook doesn't fully support check mode,
    so a run may stop early; it then says where.
  - **Rollback:** every successful install records its playbook commit and
    answers (the last 10). Rolling back backs up the database, checks
    that commit out and reinstalls; the playbook stays held there until
    the next update.
  - **Restore** any database dump on this computer: services stop, the
    current database is dumped first, then replaced.
  - **Scheduled backups** (off until you turn them on): a systemd timer on
    the server dumps the database by itself (`/matrix/interzone-backups`,
    keeping the newest N); download them for Restore.
  - **Backup test:** `ctrl+t` on Backups restores the server's newest dump
    (or, without one, this computer's) into a throwaway Postgres on the
    server, with no network, counts the accounts and rooms in it and
    deletes it all again; `t` on Restore tests the dump under the cursor.
    It catches files that are damaged, cut short or empty, checks first
    that there's room, and never touches your database.
  - **Backup buddies**, on the Backups screen: two servers keep each
    other's backups, so a seized or dead server isn't the end. Name the
    friends you keep backups for and send each the invite shown; their
    copies go to restic's `rest-server`, run at
    `https://<homeserver>/interzone-buddy/` in append-only mode, one private
    repository each, within the space you allow. Paste a friend's invite
    and each scheduled backup also goes there, encrypted with restic under
    a key only your interzone holds: write it down. On a new computer,
    paste the invite and the key again, then Restore › `b` brings the
    newest copy back. Needs a real certificate (Let's Encrypt or your own);
    the images come through the registry mirror.
  - **Alerts** (off until you turn them on): a systemd timer on the
    server checks it every few minutes, even when your computer is off,
    for failed `matrix-*` services, the homeserver not answering, a
    certificate expiring within 14 days, a disk over 90% full and a mirror
    (registry, packages, playbook) not answering, and
    sends a message when that changes (once when something breaks, once
    when it's fixed) to an ntfy topic, or as `{"text": …}` to a webhook
    such as a Hookshot room, Slack, Discord or Mattermost, or straight
    into a Matrix room as formatted messages (a coloured headline and a
    list), posted by an account you make for it with its access token.
    Use a room on another server for that, or ntfy: an alert that your
    homeserver is down can't come through it. Applying sends
    a test message. Once a day it also looks at the playbook's changelog
    and sends the entries newer than your last update, marking with ★
    those about your homeserver or enabled components.
    On Synapse it also watches the requests (its access log when Live map
    turned it on, nginx's otherwise): one person, address or server
    suddenly making ten times its usual (60 a minute at least), and no
    requests from other servers for 15 minutes after steady traffic, as
    filtering or a cut-off looks. **Abuse alerts** read the database for
    the last hour: far more sign-ups than the month's usual (10 at least),
    someone here inviting 20 or more people, someone here joining 15 or
    more rooms, or a room getting 50 or more joins; each is told once
    while it lasts, with the fix: the "new in a day" filter on Users, then
    `X`, and `x` on Sign-up tokens. A **report** goes out weekly (or daily,
    or never): accounts, active and new people, rooms, federation servers
    and failing ones, requests, database and media size, disk use beside
    the last report's, and the age of the newest backup.
  - **Users** (Synapse): totals at the top (people, active in the last
    30 days, admins, new, rooms, media), then everyone with how recently
    they were seen; the one selected opens into a card with when they
    joined, their sessions, rooms, uploaded media, email and picture,
    and the room they came in by and who invited them there. People in
    their first week carry a `new` chip. In kitty and Ghostty (not inside tmux) the card shows the picture
    itself, and Rooms' card the room's, once the cursor rests on a row
    for a moment; fetched as a small thumbnail and kept for the run.
    Beside the list, the card runs from the top of the screen to the
    bottom with **all there is about them**, read once the cursor rests
    on them (`i` reads it again) and kept for the run; `pgup`/`pgdn` and
    `shift+↑↓` scroll it, as does the mouse wheel over it. Their activity (messages in the last 30 days and
    year, the last one, a bar a day, and a timeline from the day they
    joined to now with their sessions last used, uploads, reports of
    their messages and their last message on it), every session with its address and
    app, every address they connected from, their rooms (with admin and
    mod marked, and direct chats counted), latest uploads, how they sign
    in (SSO), guest, erased and suspended, the privacy policy accepted, a
    rate-limit override, the apps getting their notifications, reports of
    their messages and reports they made, and interzone's changes to
    them. Rooms' card the same way: topic, who can join, who reads the
    history, guests, version, encryption and the directory; activity and
    forward extremities; who has power, members by server, this server's
    members and the latest joins and leaves; the spaces it's in or holds,
    its reports and interzone's changes. The activity, the power in each
    room and the spaces listing a room are read from the database, over
    SSH: with the admin API alone they're left out.
    **Spaces** lists the server's spaces as Rooms lists rooms, with how
    many rooms each holds; `enter` on one shows its rooms in Rooms, and
    `esc` all of them again. Rooms and Spaces open on the list they last
    loaded while the fresh one comes.
    Bridges' puppets and bots are folded into a group per bridge. `/`
    searches, `f` filters (admins, active, inactive, deactivated) and `o`
    sorts (last seen, name, joined, media, rooms, devices), as does a click
    on a column's title in Users, Rooms and Federations. `C` on Users,
    Rooms, Federations, Live map and Media lists every column the list
    can have, to show or hide each (the name always stays), kept per
    screen and server. Besides the usual ones there are Users' id, email,
    files, kind and state; Rooms' local members, servers, state events,
    files, kind, creator, alias and id; Federations' status, address and
    when sending began failing and is next tried; Live map's address,
    network and requests in the last hour; and Media's last upload (or
    last opened) and average size. When they don't all fit, the ones
    `C` turned on are the last left out. Every column sorts, the extra
    ones too: a click on its title, or `o` stepping through them (`s` on
    Media, whose `o` deletes old uploads); text goes A to Z, figures and
    dates biggest and newest first, the blank last. `O` (`S` on Media),
    or a second click on the column, turns the order round, `↑` marking
    its title; the next sort starts the usual way again. `E` exports the
    list as filtered and sorted, with the columns `C` shows (all of them,
    not only those that fit; on Users, bridges' folded accounts too), to
    a CSV and a JSON file in the home folder. `V` keeps the list's
    filters, sort, its direction and columns as a named view (enter on
    "save this view", then a name), to bring back with enter; `x`
    forgets one. Views are kept per screen and server, and `ctrl+k`
    lists them too ("Users › view: …"), opening the screen with it on. Reset passwords, grant or
    remove admin rights, sign someone out everywhere, deactivate and
    reactivate, through the admin API from inside the Synapse container.
    Nothing needs to be exposed publicly.
    With MAS (Matrix Authentication Service), accounts are changed with
    `mas-cli` in its container instead, and signing in needs only the
    admin's username: MAS issues the session.
    `k` sets up the **admin API over HTTPS**: it serves `/_synapse/admin`
    on the homeserver's hostname from the next Update (already served
    when Ketesa or Element Admin runs), with an admin's access token
    pasted there. Users, Rooms, Federations and Media's changes then go
    from this computer straight to the API; SSH only reads what the API
    hasn't (the bridges' registrations, room sizes and activity, who
    shares rooms with each server, Media's figures). When the API doesn't
    answer, SSH does it all, as before.
    `ctrl+t` in Users, Rooms, Federations and Reports pins that tab to one
    way: the **admin API** only (no SSH at all; figures only the database
    has are left out, and what only SSH can do says so) or the
    **playbook** only (everything over SSH, as without the API). The keys
    line shows which it uses now; each tab remembers its own.
    **Tuwunel** serves most of the same admin API, so Users, Rooms and
    Federations work on it too, through the API alone once `k` has set it
    up (without Synapse's database figures; Media and Live map need
    Synapse).
    **Continuwuity** has no admin API, so with the token of an account in
    its admin room (`k`), Users and Rooms send `!admin` commands there over
    HTTPS and read its bot's answers: the accounts, which are deactivated,
    and who's an admin (the admin room's members); creating accounts,
    passwords, admin rights, signing out and deactivating (it can't
    reactivate); the rooms with their members, and banning them.
    **Conduit** works the same way with its own, smaller set of commands:
    listing accounts (it leaves deactivated ones out) and rooms, creating
    accounts and deactivating them. It can't set passwords, make admins,
    sign people out or ban rooms from there.
  - **Rooms** (Synapse): every room the server knows of, biggest first
    (`/` searches their names, aliases and IDs; the letters typed may be
    spread out, `mxhq` finds Matrix HQ, and the ones found are lit),
    with its members (and how many are from this server), size, alias,
    creator, when it was created, and all it takes on the server's disk:
    its history (its share of the database, each table with rooms in it
    split among them by their rows there) and its media (the files its
    messages link to, other servers' as far as they're cached), read
    from the database. An encrypted room's files are hidden from the
    server, so its media shows as hidden, or "at least" for files sent
    before it was encrypted. The total shows above the list, and `o`
    sorts by size on disk, members, newest or media, or by **week**: the
    rooms whose messages grew most over the week before first, the
    column showing this week's count with ↑ or ↓ (Synapse's database). `b` blocks a room so nobody here can join it (or unblocks
    it), `h` deletes its messages older than so many days from this
    server's database, keeping those sent from here, and `x` deletes the
    room: everyone here is made to leave, it's purged and blocked. That
    can't be undone, so it asks for the word `delete` to be typed. `e`
    renames a room and sets its topic, as the admin account (which must
    be in it with the power to); on Users, `e` changes a display name.
    The Audit log keeps what each was, and `u` there puts it back. It
    signs in with the same admin account as Users.
  - **Room health** (on Rooms): a `!` marks a room worth a look, and its
    card says why and what helps: none of your people are in it (`x`
    deletes it), quiet for over a year or a big history (`h` deletes old
    history), heavy state (Maintenance's state compressor), a lot of
    media. `f` shows only those rooms, `o` can sort by the quietest, and
    `X` deletes every room none of your people are in, once `delete` is
    typed.
  - **Several at once** (Users, Rooms): `space` marks the row and moves on,
    and with any marked, Users' `X` deactivates the marked people (once
    `deactivate` is typed), and Rooms' `b` blocks and `x` deletes the
    marked rooms. `esc` unmarks them all.
  - **Room pictures** (on Rooms): `g` steps from the list through eight
    pictures of the rooms, and `G` back (or click the `g view` chip at the top);
    the brighter a room, the more lately it was active, and a click on a
    room in any of them goes back to the list on it.
    **Bubbles**, sized by disk use on a log scale. A **treemap** tiling the
    space, each box's area its disk use. **Rings**: the rooms around this
    server by their share of the disk, and around them how much of each
    is history and how much media. A **scatter** of members against disk
    use, where a heavy room with few people stands out. A **waffle** of a
    hundred squares, each 1% of the rooms' disk use. **By age**: the rooms
    quietest first, each with a bar as long as its disk use, so big rooms
    nobody uses come together at the top. **Servers**: the rooms with the
    most members, joined to the servers their members are on (read from
    the database). A **constellation**: each space a bright star joined to
    its rooms around it, and the rooms in no space a field of stars, each
    always in the same place.
  - **Federations** (Synapse): every server this one federates with, on
    the Host screen's map (placed by their name's DNS address, so a
    delegated server shows where its domain points) and in a list:
    whether sending to it works, fails, or Synapse is backing off, the
    rooms and users of theirs it shares with this server's people (read
    from the database), and its software and version, which the server
    asks the 400 working servers sharing the most users for, following
    `.well-known` delegation. `/` searches the names, `s` and `v`
    filter by status and software, `c` searches the servers' countries
    (`space` shows only those marked, `tab` hides them, `ctrl+r` clears,
    kept in saved views), `o` sorts by users, rooms,
    name, software, country or requests a minute to this server, and `t` has Synapse try a failing server again at once.
    `d` **diagnoses** the chosen server from yours, the way Synapse
    reaches it: its `.well-known` delegation, DNS, the port, the
    certificate and the federation API, stopping at the first step that
    fails, and says in plain words what that means and whose side it's on
    (SRV records aren't looked up).
    `g` swaps the map for a **graph**, a night sky with this server the
    sun in the middle, its corona beating quicker the busier it is, and
    the count of servers and requests a minute under it. Each country has
    its slice of the sky, named at its edge. A server sits nearer the more
    rooms it shares, is bigger the more of its people are in them, and
    warmer the nearer; its line in is denser the more rooms, dashed and
    flickering amber while Synapse backs off (an amber ring round it), and
    broken and red when sending fails (a red pulse round it). Requests
    flow in along the lines as sparks, and a server flares as one
    arrives. The busiest have a card (users, rooms, requests a minute,
    country); a crowded sky keeps to those. A click on one picks it: its
    line glows, and the servers of its country or software light up. A
    ring round the edge shares the sky out by software, and the servers on
    the same one are joined in faint constellations. The sky opens
    spreading out from the sun, turns slowly, servers leaving short
    trails, over a faint drifting nebula; a server first federated with in
    the last day flies in as a shooting star and is marked ✦. `g` again shows **charts**: a ring of how sending to
    them is going (working, backing off, failing), a line of the requests
    a minute from other servers over the last hour, and bars of the
    servers by country and by software; `g` again shows a **globe**
    turning slowly, an arc from this server to each one (red when sending
    fails), that a drag with the mouse turns by hand; `g` once more is the
    map. Each
    server's row has its last 15 minutes as a sparkline, and its card the
    last hour. The
    map is live: comets run from each server as it sends requests, read
    every five seconds from the server's logs, and its card says how many
    a minute. Finding every server's software takes minutes, so the list
    is kept: it opens at once with the last one, and an update only asks
    the servers it doesn't know yet, and all of them again once a day.
  - **Live map** (Synapse): the server's people on the map, each at the
    address they last used, with a line to the server that shines and
    runs faster the more requests a minute they make, and the busiest
    named on the map (`n` hides the names, on the map and in the list).
    `g` switches the map for Federations' **graph**, with people for
    servers: nearer the more requests they made in the last hour, bigger
    the more a minute now, each town its slice of the sky, the people on
    the same network joined, the busiest with a card, someone new today
    flying in as a shooting star. `g` again shows **charts**: a ring of who's active this
    minute against who's been idle this week, a line of the requests a
    minute over the last hour, and bars of where people are and of each
    one's busiest minute; each person in the list has a 15-minute
    sparkline. The last hour is what interzone has read while watching:
    it starts when the screen is first opened, and is kept until it quits.
    Under the list's header a **networks** strip shows, for each Iranian
    network people use (TCI, MCI, Irancell…), how many were active each
    of the last 30 minutes. When a network that had 3 or more people
    active goes quiet for 3 minutes while another network's people carry
    on, a red line says so ("MCI's people all went quiet at 14:25…"):
    that network's trouble, not the server's.
    By default who made a request is guessed from nginx's access log and
    the addresses Synapse saw each user at in the last week, so people
    behind one address share its requests. `e` turns on Synapse's own
    access log (`synapse.access` at INFO, the rest stays at WARNING),
    which says exactly who made each request, from the next Update;
    `e` again turns it off.
    On Live map and Federations, `p` **replays** the last day: the server
    adds up its logged requests per 10 minutes, the map shows the chosen
    ten minutes' rates under a timeline of the day, `[` and `]` step,
    `space` plays it through in about a minute, and `esc` goes back to
    live.
  - **Media** (Synapse): what the media store holds, from the database:
    files uploaded here and copies cached from other servers, each with how
    much nobody opened in 90 days, then the uploaders (`tab`: the servers
    the copies are from), biggest first. `p` clears cached copies nobody
    opened for some days (they're fetched again when someone does), `o`
    deletes this server's own uploads nobody opened for longer (avatars
    kept; `delete` is typed), and on an uploader `q` quarantines their
    files and `x` deletes them. `space` marks uploaders; `q` and `x` then
    take everyone marked, and `esc` unmarks.
  - **Reports** (Synapse, key `!`): the messages people reported to the
    admins, newest first, with the room, who sent and who reported it, the
    reason and what the message said. `enter` goes through them one at a
    time, the whole message shown: each one dealt with (or skipped with
    `n`) brings up the next, `esc` goes back to the list. `x` dismisses a report; for a sender
    of this server's, `m` deletes their messages in that room and `d`
    deactivates them; `b` blocks the room. `space` marks reports; `x`,
    `m`, `d` and `b` then take all marked (each sender and room once), and
    `esc` unmarks.
  - **Server notices** (Users, `m`, Synapse): a message from the server to
    everyone, the people seen in the last 30 days, the admins, the people
    the list shows or one person, into a room of its own they can't leave
    or answer in; to announce maintenance, the form names the quietest
    hour once Trends has read the week. The first `m` turns Synapse's
    server notices on, from the next Update.
  - **Inactive accounts** (Users): the filter also has "gone 6 months" and
    "gone a year" (not seen since, or never and made before then), and
    "new in a day" for a raid's accounts; `X` deactivates everyone such a
    filter shows but the admins, once `deactivate` is typed.
  - **Telegram import** (Rooms, `T`): a Telegram group moves over with
    its history. In Telegram Desktop, the group's ⋮ menu › Export chat
    history, as JSON with photos and files; give `T` its folder. A new
    room gets every message, sent by you and led by who wrote it and when
    (Telegram's clock for whoever exported it), with bold, links and code
    kept, replies quoted, forwards noted, and photos, stickers, voice
    messages, videos and files uploaded (a file over the server's upload
    limit is named instead). Give it an address for anyone with the link
    to join, or invite Matrix IDs. It goes from this computer through the
    server's client API as the admin, with Synapse's rate limit lifted
    for the admin while it runs; the footer counts the messages in.
  - **Database** (Rooms, Synapse): the database's size and its biggest
    tables, over SSH; when room state is most of it, a pointer to
    compressing it and vacuuming after.
  - **Reachability:** the other way round, what the server itself
    reaches, checked from it over SSH: two sites inside Iran and two
    outside, Docker Hub, GitHub, the interzone mirror and the IPFS swarm,
    matrix.org and the three busiest servers it federates with. Each
    shows its time or why it failed, and a strip of the last 24 hours.
    It's checked every 5 minutes while the screen is open, and the strip
    only covers those times, kept per server. When the world outside Iran
    is cut off but Iran answers, it says so, and if installs don't already
    come from in-country mirrors, points at Blackout in the setup.
  - **Seen from outside** (key `O`): the server as the internet sees it,
    from this computer, any time: DNS, ports, federation, what apps find,
    and every hostname's certificate with the days it has left (a warning
    under 14, an error under 7). Review runs the same before a deploy, and
    Alerts now watch every hostname's certificate, not only the
    homeserver's. It also asks [OONI](https://ooni.org)'s public
    measurements whether the base domain and the homeserver's hostname
    were found blocked anywhere in the last 30 days, in which countries,
    by how many tests and since when (a confirmed block page is an error).
    Only the hostnames are sent to OONI.
  - **Dashboard:** tiles for CPU, memory, disk and containers; the OS,
    kernel, Docker version and uptime; load, swap, every disk and the
    backup timer; the containers using the most; certificate expiry for
    every hostname; and each container's state, health check, restarts,
    CPU, memory and network traffic. A history card draws load, memory
    and disk over the last 30 days as sparklines, and says when the disk
    fills up at the rate it grew this week: a small `interzone-stats` timer,
    installed the first time the Dashboard opens, notes them on the server
    every 10 minutes. Wide terminals get the cards side by
    side, the compact layout stacks them. While it's open it refreshes
    itself every 5 seconds (certificates every 5 minutes, or on `r`), the
    meters springing to each new reading. Each card is a panel: `tab`
    (or `←→`) moves between them, `enter` or a click on the one in focus
    zooms it across the screen with what goes with it (CPU with the
    heaviest containers and the history, the containers tile with every
    container), and `esc` shows them all again.
  - **City:** the Dashboard's containers as a skyline at night: a building
    each, as tall as the memory it uses, more windows lit the more CPU it
    takes, and the bridges to Telegram, Signal and the rest as bridges
    over a river with their traffic crossing. A service that stopped goes
    dark and stays in the picture until it's back, a deploy puts up cranes
    and scaffolding, and the sky is the server's weather. `←→` or a click
    picks one and says its state, memory and CPU; `r` refreshes.
  - **Trends** (`T`): messages this server's people sent each day over
    the last year, as a heatmap of weeks by weekday (counted in Synapse's
    database, encrypted ones included); **when it's busy**, the last
    week's requests to the homeserver as a punchcard of weekdays by hour
    (this computer's clock), with the busiest and quietest hours named, counted in
    Synapse's logs once per visit and again on `r`; the disk over the days the
    `interzone-stats` timer noted it, with the 90% line and, while it
    grows, a line on at the last week's rate to the day it's full; and
    the updates installed from here on a timeline, a rollback (an install
    going back to an earlier one's playbook) marked `↶`. **If you grow**
    scales this server's own figures (messages a day over the last month,
    the disk's growth over the last week, memory beyond what the setup
    needs empty, and load) from its people to more (`+` and `-` step
    through 10 to 100,000), and says what a server for that needs:
    memory, CPUs, and disk for a year, keeping a fifth free; what's more
    than this server has is marked.
  - **Audit log** (`J`): every change made to the server from interzone,
    newest first: accounts, rooms, media, reports, sign-up tokens, and
    every install, backup, restore and other run, with when, as which
    admin account, by which route (admin API, playbook over SSH, admin
    room, MAS) and whether it worked. Reading isn't noted, and passwords
    never are. It's kept on this computer, a JSON line a change in
    `~/.local/share/interzone/audit.jsonl`; `e` saves this server's as CSV.
    `u` undoes the change selected, here or on its "changed" entry in
    Logs, after a `y`: someone made or unmade an admin, a room blocked or
    unblocked, a sign-up token made, revoked or restored, and with MAS
    someone deactivated or reactivated. Deleting can't be undone, nor
    reactivating on Synapse alone (it needs a new password; `d` in Users
    does that).
  - **Logs**: everything interzone itself did, on every server, newest
    first, at four levels. **error**: failed runs, tasks and changes, and
    interzone stopping on one; **warn**: every error a screen shows;
    **info**: interzone starting and stopping, each key pressed and click
    (and on what), each screen opened, form sent, run and its steps,
    change and ✓ note; **debug**: also each message between parts of the
    app, admin call, Ansible play, command run, HTTP request (with its
    status and how long it took), line of a run's output, and that
    something was typed. What's typed, scripts sent to the server, and
    URLs' queries and logins aren't logged, as they can carry passwords
    and tokens. `v` picks the lowest level shown, `L` the lowest recorded
    (everything at first; kept, and `INTERZONE_LOG` overrides it for a
    run). `enter` shows what an entry is about: the person or room it
    names, in Users or Rooms, or else the screen it happened on. `f`
    follows: new entries come in on top as they're logged, until `f`
    again or you leave. `/` searches; the columns sort (`s`, `S` or a click on a
    title), `C` adds the screen and how long a call took, and `E`
    exports what's shown. It's in
    `~/.local/share/interzone/interzone.log`, JSON lines, moved to
    `interzone.log.1` past 10 MB. `b` saves a **help bundle** to send to
    someone helping you: a zip in the home folder with interzone's
    version, the server's setup in outline (homeserver, components,
    sign-up, backups, alerts), its last known state (system, disks,
    containers, certificates), the log and the changes that failed.
    Server names, domains, hosts, logins, Matrix IDs, email and IP
    addresses, passwords and tokens are replaced with placeholders; look
    through it before sending it anyway.
    The Dashboard, Users and the logs' service list open with what they
    showed last time and refresh in the background.
  - **Health in the header:** once a server is installed, a dot says
    whether `matrix.<domain>` answers over HTTPS from this computer and how
    many days its certificate has left, checked every minute
    (`INTERZONE_HEALTH=off` turns it off).
  - **Fine-tune:** every variable of every playbook role, the playbook's
    own and the ones installed from `requirements.yml` (about 100 roles
    and 8,600 settings), with its documentation, the role's default, the
    value the playbook's `group_vars` sets instead, and yours. The roles
    in your setup are listed first, and `/` searches every role at once.
    Changes are written into `vars.yml` and applied on the next update.
  - **Maintenance:** the playbook's own maintenance, one tab each.
    *Services* starts, stops or reinstalls every service or one group of
    them (`start-all`, `stop-group`, `install-SERVICE`); reinstalling
    everything runs `setup-all`, which also removes the components you've
    turned off, where a normal update leaves them installed. *Disk space* shows
    what takes the server's disk (free space, the largest directories in
    `/matrix`, Synapse's local and cached remote media, Docker's images),
    removes Docker data nothing uses (`run-docker-prune`), and on Synapse
    sets how many days media cached from other servers is kept
    (`media_retention`), saved so later updates keep it. *Vacuum* runs
    one of the five Postgres `VACUUM` presets, *Upgrade* moves Postgres to
    its newest major version (keeping the old data), *Compress* runs
    rust-synapse-compress-state, *Tags* runs any playbook tags with extra
    vars, and *Uninstall* runs the playbook's `remove-all` after you type
    the domain. Manage's *Database shell* opens `psql` on the server right
    in the terminal.
  - **Drift check** (Server): where the server and interzone part ways.
    **Not applied yet**: settings changed in interzone since the last
    install, which the next Update applies. **Edited by hand**: lines of
    vars.yml on this computer that differ from what interzone wrote,
    which the next Update overwrites (Setup › Settings' extra vars.yml
    lines keep them). **Changed on the server**: matrix-* units and config
    files under /matrix changed since the last install, and matrix-*
    containers no unit runs, read as root over SSH. Some services rewrite
    their own config when they start (bridges do), so look before
    worrying. `r` checks again.
  - **Invite card** (key `I`): saves `~/interzone-invite-<domain>.html`,
    a page to print and cut into four cards, in Persian and English: a
    QR code to the mirror's Android apps (Element X, Element, FluffyChat
    and Sable, at `https://infamous.g0th.ir/apps/`, for when app stores
    are blocked), the server to enter in the app, and the sign-up token
    when sign-up through MAS is open. Conduit's family uses the admin
    password as its registration token, so their cards say to ask the
    admin instead.
  - **Keep less** (key `K`): for a server that may be seized, keeps as
    little as it can about who used it: no access logs at the proxy or
    Synapse, the addresses each account used forgotten after a day (not
    28), no presence, deleted messages purged within the hour (not a
    week), forgotten rooms after a day and other servers' media after a
    week unseen. On Synapse it can also delete every message after 30
    days, 90 days or a year. The screen lists each change before it's
    deployed; the live map and the traffic alerts stop, having no logs
    to read. The host's own journal is left as it is.
  - **Change the address** (key `H`): when the homeserver's hostname
    is blocked, moves what apps and other servers connect to (the
    playbook's `matrix_server_fqn_matrix`, `matrix.<domain>` until now)
    to a new hostname on any domain, after checking its DNS points at the
    server, and deploys. Accounts, rooms and every `@user:domain` stay as
    they are; apps signed in at the old address sign in again. If you
    serve the base domain's `/.well-known` yourself, point it at the new
    name too.
  - **Move to another server:** stops and disables the old server,
    streams `/matrix` to the new one through this computer, then installs
    there (following the playbook's migration guide).
  - **Several servers:** each has its own answers and playbook copy;
    switch on the Servers screen (in the menu, or `s` on Welcome) or with
    `interzone servers use NAME`. The Servers screen shows them side by
    side: whether each answers now (asked from this computer on opening
    it), and its people, disk use and federations down as interzone last
    read them on that server's screens, with how long ago that was.
  - **Take over a server set up by hand:** if you installed
    matrix-docker-ansible-deploy yourself, `i` on Welcome or the Servers
    screen (or `interzone import PATH`) reads its `vars.yml` and
    `inventory/hosts` and keeps every setting and secret: variables
    interzone has no question for are carried over as you wrote them,
    comments included, and ones interzone would add are held at the
    playbook's defaults. Your files are only read; interzone works on a
    copy of the playbook and keeps the original `vars.yml` to compare
    with, so the first Review lists each variable that would change.
  - **What can't be undone stays put:** once a server is installed or
    imported, the setup locks its domain (every user and room ID ends in
    it), its homeserver (none reads another's database) and, on Synapse,
    MAS on or off (moving accounts either way is a migration of its
    own). Locked choices are marked and say why; presets keep them; and a
    deploy whose answers differ anyway, say from a hand-edited answers
    file, stops before writing `vars.yml`. Uninstalling unlocks them.
  - **Self-update** from the newest release, checked against its
    `SHA256SUMS`. The first start of a new version shows its release
    notes, once ("What's new in interzone"); any key closes them.
- **Fully offline installs** with `interzone bundle` (see below).
- **Certificates that work offline:** Let's Encrypt, a generated self-signed
  wildcard certificate, your own certificate (copied from this computer, or
  already on the server), or no HTTPS.
- **Install locally or over SSH.**
- **Remembers your answers** in `~/.config/interzone/config.json` (mode
  `0600`; other servers in `servers/NAME.json`). Re-run interzone to change anything.
