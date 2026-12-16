package deploy

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// A backup nobody has restored is a hope. The test loads one into an empty
// Postgres with no network, beside the real one, counts what came back and
// deletes it all again; the server's own database is never touched.

// BackupTest is what a restored backup held.
type BackupTest struct {
	File      string
	Databases int
	Tables    int
	Users     int // Synapse's, without deactivated and bridged ones; -1 with other homeservers
	Rooms     int
	Took      time.Duration
}

// backupTestScript runs as root on the server. UPLOADED is 1 when the dump
// comes on stdin. The last line it prints is file|databases|tables|users|rooms.
const backupTestScript = `set -eu
name=interzone-backup-test
image=$(docker inspect -f '{{.Image}}' matrix-postgres 2>/dev/null) || { echo "the server's Postgres (matrix-postgres) isn't running" >&2; exit 1; }
docker rm -fv $name >/dev/null 2>&1 || true
rm -rf /matrix/$name.*
work=$(mktemp -d /matrix/$name.XXXXXX)
trap 'docker rm -fv $name >/dev/null 2>&1 || true; rm -rf "$work"' EXIT
trap 'exit 1' HUP INT TERM
need=$(du -sk /matrix/postgres/data | cut -f1)
free=$(df -Pk /matrix | awk 'NR==2{print $4}')
if [ "$free" -lt "$((need + 1048576))" ]; then
  echo "not enough room to restore a copy: it can take $((need / 1024 + 1024)) MB and /matrix has $((free / 1024)) MB free" >&2; exit 1
fi
if [ "$UPLOADED" = 1 ]; then
  f=$work/upload.sql.gz; cat > "$f"
else
  f=$(ls -1t "$DIR"/*.sql.gz 2>/dev/null | head -n 1)
  [ -n "$f" ] || { echo "there are no backups in $DIR on the server" >&2; exit 1; }
fi
gzip -t "$f" 2>/dev/null || { echo "the file is damaged: $(basename "$f") doesn't unpack" >&2; exit 1; }
gunzip -c "$f" | tail -n 20 | grep -q 'database cluster dump complete' || { echo "the backup is cut short: $(basename "$f") has no end" >&2; exit 1; }
mkdir "$work/pg"
docker run -d --rm --name $name --network none --shm-size 256m --cpu-shares 256 -v "$work/pg:/pg" -e PGDATA=/pg/data \
  -e POSTGRES_USER=interzone_test -e POSTGRES_HOST_AUTH_METHOD=trust "$image" -c fsync=off -c full_page_writes=off >/dev/null
i=0
# Over TCP: the socket also answers while the image is still setting up.
until docker exec $name pg_isready -q -h 127.0.0.1 2>/dev/null; do
  i=$((i + 1)); [ $i -lt 90 ] || { echo "the throwaway Postgres didn't start" >&2; exit 1; }
  sleep 1
done
q() { docker exec $name psql -h 127.0.0.1 -U interzone_test -d "$1" -At -c "$2"; }
gunzip -c "$f" | docker exec -i $name psql -h 127.0.0.1 -U interzone_test -d postgres -q -v ON_ERROR_STOP=1 -o /dev/null >&2
dbs=$(q postgres "SELECT datname FROM pg_database WHERE NOT datistemplate AND datname NOT IN ('postgres', 'interzone_test')")
n=0; tables=0; users=-1; rooms=-1
for db in $dbs; do
  n=$((n + 1))
  tables=$((tables + $(q "$db" "SELECT count(*) FROM pg_tables WHERE schemaname NOT IN ('pg_catalog', 'information_schema')")))
done
[ "$tables" -gt 0 ] || { echo "the backup restores, but it is empty" >&2; exit 1; }
if [ "$SYNAPSE" = 1 ]; then
  users=$(q synapse 'SELECT count(*) FROM users WHERE deactivated = 0 AND appservice_id IS NULL')
  rooms=$(q synapse 'SELECT count(*) FROM rooms')
fi
echo "$(basename "$f")|$n|$tables|$users|$rooms"
`

// testBackup restores Options.Backup, or the server's newest backup, into
// a throwaway Postgres. Without one on the server, this computer's newest.
func (r *Runner) testBackup(ctx context.Context) error {
	r.begin(StepTestBackup)
	src := r.opts.Backup
	if src == "" {
		out, err := r.output(ctx, r.cfg.Target, "ls "+ServerBackupDir+"/*.sql.gz 2>/dev/null || true")
		if err != nil {
			return err
		}
		if local := ListBackups(r.cfg.Domain); strings.TrimSpace(out) == "" {
			if len(local) == 0 {
				return fmt.Errorf("there's no backup to test, on the server or here; make one first")
			}
			src = local[0].Path
			r.note(StepTestBackup, "the server keeps no backups; testing the newest on this computer")
		}
	}
	var dump io.Reader = strings.NewReader("")
	up, syn := "0", "0"
	if src != "" {
		f, err := os.Open(src)
		if err != nil {
			return err
		}
		defer f.Close()
		dump, up = f, "1"
		r.note(StepTestBackup, "sending "+filepath.Base(src)+" to the server…")
	}
	if r.cfg.Homeserver == "synapse" {
		syn = "1"
	}
	r.note(StepTestBackup, "restoring it into a throwaway Postgres; a big database takes a while…")
	start := time.Now()
	script := "UPLOADED=" + up + " SYNAPSE=" + syn + " DIR=" + ServerBackupDir + "\n" + backupTestScript
	cmd := targetCmd(ctx, r.cfg.Target, asRoot("sh -c "+shellQuote(script)))
	cmd.Stdin = io.MultiReader(strings.NewReader(r.cfg.Target.BecomePass+"\n"), dump)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		why := lastLine(stderr.String(), err)
		if src != "" {
			why = strings.ReplaceAll(why, "upload.sql.gz", filepath.Base(src))
		}
		return fmt.Errorf("the backup did not pass: %s", why)
	}
	t, err := parseBackupTest(string(out))
	if err != nil {
		return err
	}
	if src != "" {
		t.File = filepath.Base(src)
	}
	t.Took = time.Since(start)
	r.result.Tested = t
	r.note(StepTestBackup, fmt.Sprintf("%s restores: %d databases, %d tables; the copy is deleted again", t.File, t.Databases, t.Tables))
	return nil
}

func parseBackupTest(out string) (*BackupTest, error) {
	f := strings.Split(lastLine(out, nil), "|")
	if len(f) != 5 {
		return nil, fmt.Errorf("the test didn't finish: %q", lastLine(out, nil))
	}
	t := &BackupTest{File: f[0]}
	for i, to := range []*int{&t.Databases, &t.Tables, &t.Users, &t.Rooms} {
		n, err := strconv.Atoi(f[i+1])
		if err != nil {
			return nil, fmt.Errorf("the test didn't finish: %q", lastLine(out, nil))
		}
		*to = n
	}
	return t, nil
}
