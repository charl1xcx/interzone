package deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// ── Backup buddies ─────────────────────────────────────────────────
//
// Two servers keep each other's backups. The host runs restic's
// rest-server behind the playbook's Traefik at
// https://<homeserver>/interzone-buddy/, append-only (a seized sender
// can't delete what it sent) with one private repository a friend. The
// sender's scheduled backup also streams its dump into that repository
// with restic, encrypted with a key only the sender's interzone config
// holds; the host sees encrypted chunks, their size and when they came.

const (
	resticImage     = "restic/restic:0.20.0"
	restServerImage = "restic/rest-server:0.15.0"
	buddyDir        = "/matrix/interzone-buddy"
	// buddyEnv tells restic on the sender where to send and the key.
	buddyEnv = "/matrix/interzone-buddy-send.env"
)

const buddyHostPlay = `- name: Keep friends' Matrix backups
  hosts: matrix_servers
  become: true
  gather_facts: false
  vars:
    interzone_kept: "{{ interzone_guest_passwords | length > 0 }}"
  tasks:
    - name: Make the folder
      ansible.builtin.file:
        path: ` + buddyDir + `
        state: directory
        mode: "0700"
      when: interzone_kept | bool

    - name: Pull rest-server
      ansible.builtin.command: docker pull {{ interzone_image }}
      changed_when: false
      when: interzone_kept | bool

    - name: Start the password list afresh
      ansible.builtin.file:
        path: ` + buddyDir + `/.htpasswd.new
        state: absent
      when: interzone_kept | bool

    - name: Add each friend
      ansible.builtin.command:
        argv: [docker, run, --rm, -i, -v, "` + buddyDir + `:/data", --entrypoint, htpasswd, "{{ interzone_image }}",
               "-i{{ 'c' if ansible_loop.first else '' }}B", /data/.htpasswd.new, "{{ item.key }}"]
        stdin: "{{ item.value }}"
      loop: "{{ interzone_guest_passwords | dict2items }}"
      loop_control:
        extended: true
        label: "{{ item.key }}"
      no_log: true
      when: interzone_kept | bool

    - name: Use the new list
      ansible.builtin.command: mv ` + buddyDir + `/.htpasswd.new ` + buddyDir + `/.htpasswd
      when: interzone_kept | bool

    - name: Install the service
      ansible.builtin.copy:
        dest: /etc/systemd/system/interzone-buddy.service
        mode: "0644"
        content: |
          [Unit]
          Description=Keep friends' Matrix backups (interzone)
          Requires=docker.service
          After=docker.service matrix-traefik.service

          [Service]
          ExecStartPre=-/usr/bin/env docker rm -f interzone-buddy
          ExecStart=/usr/bin/env docker run --rm --name interzone-buddy --network traefik \
            -v ` + buddyDir + `:/data \
            -e "OPTIONS=--append-only --private-repos --max-size {{ interzone_space }}" \
            --label traefik.enable=true \
            --label traefik.docker.network=traefik \
            "--label=traefik.http.routers.interzone-buddy.rule=Host(` + "`{{ interzone_host }}`" + `) && PathPrefix(` + "`/interzone-buddy/`" + `)" \
            --label traefik.http.routers.interzone-buddy.entrypoints=web-secure \
            --label traefik.http.routers.interzone-buddy.tls=true \
            {% if interzone_acme %}--label traefik.http.routers.interzone-buddy.tls.certResolver=default {% endif %}\
            --label traefik.http.routers.interzone-buddy.middlewares=interzone-buddy-strip \
            --label traefik.http.middlewares.interzone-buddy-strip.stripprefix.prefixes=/interzone-buddy \
            --label traefik.http.services.interzone-buddy.loadbalancer.server.port=8000 \
            {{ interzone_image }}
          ExecStop=/usr/bin/env docker stop interzone-buddy
          Restart=always
          RestartSec=10

          [Install]
          WantedBy=multi-user.target
      when: interzone_kept | bool

    - name: Start it
      ansible.builtin.systemd:
        name: interzone-buddy.service
        enabled: true
        state: restarted
        daemon_reload: true
      when: interzone_kept | bool

    - name: Find whose backups are here
      ansible.builtin.find:
        paths: ` + buddyDir + `
        file_type: directory
      register: interzone_found
      when: interzone_kept | bool

    - name: Delete the backups of friends no longer kept
      ansible.builtin.file:
        path: "{{ item.path }}"
        state: absent
      loop: "{{ interzone_found.files | default([]) }}"
      loop_control:
        label: "{{ item.path | basename }}"
      when: interzone_kept | bool and (item.path | basename) not in interzone_guest_passwords

    - name: Stop keeping backups
      ansible.builtin.systemd:
        name: interzone-buddy.service
        enabled: false
        state: stopped
      failed_when: false
      when: not interzone_kept | bool

    - name: Remove the service and every friend's backups
      ansible.builtin.file:
        path: "{{ item }}"
        state: absent
      loop: [/etc/systemd/system/interzone-buddy.service, ` + buddyDir + `]
      when: not interzone_kept | bool
`

// buddyHost starts, changes or stops keeping friends' backups.
func (r *Runner) buddyHost(ctx context.Context) error {
	c := r.cfg
	if len(c.BuddyGuests) > 0 && c.SSL.Mode != "letsencrypt" && c.SSL.Mode != "custom" {
		return fmt.Errorf("friends' restic needs a certificate it can trust: use Let's Encrypt or your own")
	}
	guests := map[string]string{}
	for k, v := range c.BuddyGuests {
		guests[k] = v
	}
	vars, _ := json.Marshal(map[string]any{"interzone_guest_passwords": guests, "interzone_space": int64(max(c.BuddySpace, 1)) * 1_000_000_000,
		"interzone_host": c.ClientHost(), "interzone_acme": c.SSL.Mode == "letsencrypt", "interzone_image": c.Image(restServerImage)})
	return r.play(ctx, StepBuddyHost, "buddy-host", buddyHostPlay, "-e", string(vars))
}

// buddyEnvTask writes where restic sends and its key, or removes them.
const buddyEnvTask = `    - name: Tell restic where the friend's server is
      ansible.builtin.copy:
        dest: ` + buddyEnv + `
        mode: "0600"
        content: |
          RESTIC_REPOSITORY={{ interzone_buddy_repo }}
          RESTIC_PASSWORD={{ interzone_buddy_password }}
      no_log: true
      when: interzone_buddy_repo != ''

    - name: Forget the friend's server
      ansible.builtin.file:
        path: ` + buddyEnv + `
        state: absent
      when: interzone_buddy_repo == ''
`

// buddySend is the backup script's part that streams the new dump, $f,
// to the friend's server.
const buddySend = `          if [ -s ` + buddyEnv + ` ]; then
            restic() { docker run --rm -i --env-file ` + buddyEnv + ` -v /matrix/interzone-buddy-cache:/root/.cache/restic {{ interzone_restic }} "$@"; }
            restic cat config >/dev/null 2>&1 || restic init
            gunzip -c "$f" | restic backup --quiet --stdin --stdin-filename matrix.sql --tag interzone
          fi
`

const buddyFetchPlay = `- name: Get the newest backup from a friend's server
  hosts: matrix_servers
  become: true
  gather_facts: false
  tasks:
` + buddyEnvTask + `
    - name: Make the backups folder
      ansible.builtin.file:
        path: "{{ interzone_dir }}"
        state: directory
        mode: "0700"

    - name: Restore the newest dump into it
      ansible.builtin.shell: |
        set -euo pipefail
        f="{{ interzone_dir }}/$(date +%Y-%m-%d-%H%M).sql.gz"
        docker run --rm --env-file ` + buddyEnv + ` {{ interzone_restic }} dump latest matrix.sql | gzip -c > "$f.part"
        chmod 600 "$f.part"
        mv "$f.part" "$f"
      args:
        executable: /bin/bash
`

// buddyFetch puts the newest dump on the friend's server into the
// server's backups folder, for StepFetchBackups to bring here.
func (r *Runner) buddyFetch(ctx context.Context) error {
	if r.cfg.BuddyRepo == "" || r.cfg.BuddyKey == "" {
		return fmt.Errorf("set the friend's invite and your key in Manage › Backups first")
	}
	vars, _ := json.Marshal(map[string]any{"interzone_buddy_repo": r.cfg.BuddyRepo, "interzone_buddy_password": r.cfg.BuddyKey,
		"interzone_restic": r.cfg.Image(resticImage), "interzone_dir": ServerBackupDir})
	return r.play(ctx, StepBuddyFetch, "buddy-fetch", buddyFetchPlay, "-e", string(vars))
}

// ValidBuddyRepo says what's wrong with an invite, or "".
func ValidBuddyRepo(s string) string {
	if s != "" && (!strings.HasPrefix(s, "rest:https://") || !strings.Contains(s, "@") || !strings.HasSuffix(s, "/")) {
		return "An invite looks like rest:https://name:password@host/interzone-buddy/name/"
	}
	return ""
}
