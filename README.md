<p align="center"><img src="docs/screenshots/title.gif" alt="interzone's name flashing in, card after card, in a new typeface, shape and colour each" width="760"></p>

# interzone

**Guides:** [Setup guide](https://itsjustadream.g0th.ir/vvvomit/interzone/wiki/Setup-guide) ·
[Blackout mode](https://itsjustadream.g0th.ir/vvvomit/interzone/wiki/Blackout-mode) ·
[Components](https://itsjustadream.g0th.ir/vvvomit/interzone/wiki/Components) ·
[Screenshots](https://itsjustadream.g0th.ir/vvvomit/interzone/wiki/Screenshots)

**راهنماها:** [راهنمای نصب](https://itsjustadream.g0th.ir/vvvomit/interzone/wiki/Setup-guide-fa) ·
[حالت قطعی](https://itsjustadream.g0th.ir/vvvomit/interzone/wiki/Blackout-mode-fa) ·
[مؤلفه‌ها](https://itsjustadream.g0th.ir/vvvomit/interzone/wiki/Components-fa) ·
[تصاویر برنامه](https://itsjustadream.g0th.ir/vvvomit/interzone/wiki/Screenshots-fa)

Also on [GitHub's wiki](https://github.com/charl1xcx/interzone/wiki).

> for autisaman
>
> ok so this thing exists bc of u which is honestly the most useful thing
> uve done since u started a telegram channel to post rimbaud quotes for
> people a decade younger than u. pushing 30 btw. we know
>
> every mirror every bridge every stupid little button u can click now. its
> the first link of yours anyone will ever actually click. nobody clicked the
> spotify ones. we all saw the new feature. we know u know
>
> with love\
> not that much of it\
> working mirrors\
> green checkmarks\
> deploys that dont fail at 4am which is when u'd be awake anyway\
> for you
>
> anyway everything cool in this repo was me and everything cringe was
> because of you. hope that clears things up
> دمت گرم </3

A friendly terminal wizard for
[matrix-docker-ansible-deploy](https://github.com/spantaleev/matrix-docker-ansible-deploy)
(MDAD). Pick a homeserver, tick the bridges, bots and services you want, and
interzone writes the inventory and runs the playbook for you, with a live
progress view.

It is built to keep working during a **country-wide internet blackout**:
every download can come from mirrors inside the country, or from other
interzone servers over IPFS.

<p align="center"><a href="docs/screenshots/boot.gif"><img src="docs/screenshots/boot.gif" alt="interzone starting: the boot screen's credits, then Welcome" width="100%"></a></p>

## Screenshots

<p align="center"><a href="docs/screenshots/welcome.png"><img src="docs/screenshots/welcome.png" alt="interzone's welcome screen" width="100%"></a></p>

**Welcome:** manage the server, or walk through the setup again with your saved answers.

<p align="center"><a href="docs/screenshots/server.png"><img src="docs/screenshots/server.png" alt="The Server step" width="100%"></a></p>

**Server:** where it runs, where downloads come from, HTTPS and networking, in one form.

<p align="center"><a href="docs/screenshots/components.png"><img src="docs/screenshots/components.png" alt="Picking bridges, clients and services" width="100%"></a></p>

**Components:** 63 bridges, bots, clients and services.

<p align="center"><a href="docs/screenshots/manage.png"><img src="docs/screenshots/manage.png" alt="The Manage menu" width="100%"></a></p>

**Manage the server:** updates, users, backups, rollback, logs and more.

<p align="center"><a href="docs/screenshots/users.png"><img src="docs/screenshots/users.png" alt="Managing the server's users" width="100%"></a></p>

**Users:** totals, a table of people with a card for the one selected, search, filter and sort.

<p align="center"><a href="docs/screenshots/dashboard.png"><img src="docs/screenshots/dashboard.png" alt="The server's dashboard" width="100%"></a></p>

**Dashboard:** CPU, memory, disk, containers and certificates as live panels to focus and zoom.

<p align="center"><a href="docs/screenshots/host-map.png"><img src="docs/screenshots/host-map.png" alt="The IPFS swarm's map of Iran" width="100%"></a></p>

**IPFS swarm:** every node sharing the mirror, placed on a map of Iran, with what each sends and receives.

## In motion

<p align="center"><a href="docs/screenshots/city.gif"><img src="docs/screenshots/city.gif" alt="The server as a city at night, a service going dark in a storm and coming back" width="100%"></a></p>

**City:** your server at night: a building for each service, taller with memory, brighter with CPU. One that dies goes dark in a storm.

<p align="center"><a href="docs/screenshots/dashboard.gif"><img src="docs/screenshots/dashboard.gif" alt="The Dashboard's heartbeat beating" width="100%"></a></p>

**Heartbeat:** every health check is a beat on the Dashboard; a missed one is a flat line.

<p align="center"><a href="docs/screenshots/federations.gif"><img src="docs/screenshots/federations.gif" alt="The servers this one federates with, on a world map and as a graph" width="100%"></a></p>

**Federations:** who your server talks to, on the map and as a graph.

<p align="center"><a href="docs/screenshots/spaces.gif"><img src="docs/screenshots/spaces.gif" alt="Spaces as a twinkling constellation" width="100%"></a></p>

**Spaces:** each space a star joined to its rooms, the rest twinkling with this week's talk.

<p align="center"><a href="docs/screenshots/rooms.gif"><img src="docs/screenshots/rooms.gif" alt="The rooms drawn as bubbles, a treemap, rings and more" width="100%"></a></p>

**Rooms:** g draws them another way: bubbles, a treemap, rings, a scatter, a waffle, by age, by server.

<p align="center"><a href="docs/screenshots/deploy.gif"><img src="docs/screenshots/deploy.gif" alt="A deploy running on its subway map" width="100%"></a></p>

**Deploy:** the run as a subway map, a station for each role as it's set up.

<p align="center"><a href="docs/screenshots/swarm.gif"><img src="docs/screenshots/swarm.gif" alt="The IPFS swarm across Iran" width="100%"></a></p>

**IPFS swarm:** the nodes sharing the mirror, live.

<p align="center"><a href="docs/screenshots/tour.gif"><img src="docs/screenshots/tour.gif" alt="A tour: the command palette, tabs and Simple mode" width="100%"></a></p>

**Getting around:** ctrl+k to go anywhere, tabs, and Simple mode.

## Community

Need help, found a bug, or just like the project? Join the Matrix space
[#interzone:foid.ir](https://matrix.to/#/%23interzone%3Afoid.ir)
or the [Telegram group](https://t.me/+6UwIu9F4gZQxNjM0).

## Features

- **Any homeserver:** Synapse, Continuwuity, Tuwunel, Conduit or Dendrite, with
  presets to start from and 63 bridges, bots, clients and services to pick.
- **Blackout-ready:** the playbook, roles, container images and OS, Docker and
  Python packages can all come from mirrors inside the country, or from other
  interzone servers over a private IPFS swarm. Blackout mode checks the mirrors
  against your server and switches to one that has everything.
- **Checks before and after:** server, ports, firewall, DNS, federation and what
  Element X needs, before anything is touched; the playbook's self-check after.
- **Manage the server:** updates with a preview, users, rooms, sign-up tokens,
  backups and restores, rollback, alerts, a dashboard, logs and every playbook
  setting.
- **Several servers**, taking over one set up by hand, fully offline installs,
  and a phone layout for Termux.

Everything in detail: [docs/features.md](docs/features.md).

## Build

```sh
make            # static binary ./interzone
```

It needs `git`, `ssh` and Ansible at run time (interzone can install Ansible
itself). How to build in a blackout from interzone's mirror, and how to run the
tests: [docs/usage.md](docs/usage.md#building-and-testing).

## Use

```sh
./interzone           # the wizard (or Manage, once installed)
./interzone apply     # deploy with saved answers, without the wizard
./interzone check     # test mirrors, the server and DNS
./interzone desktop   # add it to the desktop's app menu, with its icon
```

The wizard walks through **Server**, **Homeserver**, **Components**,
**Settings** and **Review**. `ctrl+g` switches between
**Simple** mode (six big tiles: people, rooms, updates, backups, health, help)
and **Advanced** (every screen, with tabs and `ctrl+k` to go anywhere); `?`
lists every key of the screen you're on, and everything works with the mouse
too. Options, keys, the command line, offline
bundles and where files live: [docs/usage.md](docs/usage.md).

## License

MIT, see [LICENSE](LICENSE). The playbook interzone drives,
[matrix-docker-ansible-deploy](https://github.com/spantaleev/matrix-docker-ansible-deploy),
is AGPL-3.0 and keeps its own license. The Host map's IP locations and networks are
[DB-IP Lite](https://db-ip.com/db/lite.php) (CC BY 4.0) and its borders
[Natural Earth](https://www.naturalearthdata.com/) (public domain). Federations'
undersea cables are TeleGeography's
[Submarine Cable Map](https://www.submarinecablemap.com/) (CC BY-NC-SA 3.0).
