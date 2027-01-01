package deploy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// keepBackups is how many backups of each database are kept.
const keepBackups = 7

// Target is something that can be backed up: a managed database or a database service of a Compose application.
type Target struct {
	DatabaseID, AppID int64
	Service           string
	Name, Engine      string
	// Folder holds its backup files, both on this server and in off-server storage.
	Folder, Container string
}

type recipe struct {
	extension string
	// dump and restore are shell commands run inside the container. An empty restore means download only.
	dump, restore string
}

// The passwords of Compose services live in their own environment, sometimes as a file holding them.
const mysqlLogin = `p="${MYSQL_ROOT_PASSWORD:-$MARIADB_ROOT_PASSWORD}"; f="${MYSQL_ROOT_PASSWORD_FILE:-$MARIADB_ROOT_PASSWORD_FILE}"
[ -z "$p" ] && [ -n "$f" ] && p="$(cat "$f")"; export MYSQL_PWD="$p"; db="${MYSQL_DATABASE:-$MARIADB_DATABASE}"; `

const mongoLogin = `set --; [ -n "$MONGO_INITDB_ROOT_USERNAME" ] && set -- -u "$MONGO_INITDB_ROOT_USERNAME" -p "$MONGO_INITDB_ROOT_PASSWORD" --authenticationDatabase admin; `

const redisDump = "redis-cli --rdb /tmp/dump.rdb >&2 && cat /tmp/dump.rdb && rm /tmp/dump.rdb"

// A restore needs exclusive access to tables. Open connections are dropped first, and it gives up
// on a lock instead of waiting forever.
const (
	postgresDisconnect = `psql -U "$u" -d "$d" -qtAc "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid()" >/dev/null; export PGOPTIONS="-c lock_timeout=30s"; `
	mysqlDisconnect    = `"$c" -u "$u" -N -e "SELECT CONCAT('KILL ', id, ';') FROM information_schema.processlist WHERE db='$db' AND id<>CONNECTION_ID()" | "$c" -u "$u" --force; `
	mysqlRestore       = `"$c" -u "$u" --init-command="SET SESSION lock_wait_timeout=30"`
)

var serviceRecipes = map[string]recipe{
	"postgres": {"dump",
		`u="${POSTGRES_USER:-postgres}"; pg_dump -U "$u" -Fc "${POSTGRES_DB:-$u}"`,
		`u="${POSTGRES_USER:-postgres}"; d="${POSTGRES_DB:-$u}"; ` + postgresDisconnect +
			`pg_restore -U "$u" -d "$d" --clean --if-exists --no-owner --single-transaction`},
	"mysql": {"sql",
		mysqlLogin + `[ -n "$db" ] || { echo "Set MYSQL_DATABASE on this service to back it up." >&2; exit 1; }
"$(command -v mariadb-dump || command -v mysqldump)" -u root --single-transaction --databases "$db"`,
		mysqlLogin + `c="$(command -v mariadb || command -v mysql)"; u=root; ` + mysqlDisconnect + mysqlRestore},
	"mongo": {"archive", mongoLogin + `mongodump "$@" --archive`, mongoLogin + `mongorestore "$@" --archive --drop`},
	"redis": {"rdb", redisDump, ""},
}

var engineImages = regexp.MustCompile(`(?:^|/)(postgres|postgis|mysql|mariadb|mongo|redis|valkey)(?::|@|$)`)

// ServiceEngine names the kind of database a Compose service runs, or "" when DEPLO cannot back it up.
func ServiceEngine(m Member) string {
	match := engineImages.FindStringSubmatch(m.Image)
	if m.Built || match == nil {
		return ""
	}
	switch match[1] {
	case "postgis":
		return "postgres"
	case "mariadb":
		return "mysql"
	case "valkey":
		return "redis"
	}
	return match[1]
}

func (d Database) Target() Target {
	return Target{DatabaseID: d.ID, Name: d.Name, Engine: d.Engine, Folder: d.Slug, Container: d.Container()}
}

func (e *Engine) appBackupFolder(appID int64) string {
	return "app-" + strconv.FormatInt(appID, 10) + e.Suffix()
}

// ServiceTarget describes one database service of a Compose application's live release.
func (e *Engine) ServiceTarget(appID int64, appName string, m Member) Target {
	return Target{AppID: appID, Service: m.Name, Name: appName + " · " + m.Name, Engine: ServiceEngine(m),
		Folder: e.appBackupFolder(appID) + "/" + m.Name, Container: m.Container}
}

func (t Target) recipe() recipe {
	if t.DatabaseID != 0 {
		managed := databaseEngines[t.Engine]
		return recipe{managed.extension, managed.dump, managed.restore}
	}
	return serviceRecipes[t.Engine]
}

// Restorable reports whether DEPLO can load a backup back into it.
func (t Target) Restorable() bool { return t.recipe().restore != "" }

func (e *Engine) BackupPath(t Target, file string) string {
	return filepath.Join(e.BackupDir, filepath.FromSlash(t.Folder), filepath.Base(file))
}

// Backup dumps a database to a file, copies it off the server when storage is set up, and records the outcome.
// A failed copy is recorded and reported, but the local backup still counts.
func (e *Engine) Backup(ctx context.Context, t Target) error {
	name := time.Now().UTC().Format("20060102-150405.000") + "." + t.recipe().extension
	size, err := e.dump(ctx, t, name)
	message, remote, remoteError := "", "", ""
	if err != nil {
		message = err.Error()
	} else if storage, ok := e.Storage(ctx); ok {
		key := storage.Key(t.Folder, name)
		if uploadErr := storage.Upload(ctx, key, e.BackupPath(t, name)); uploadErr != nil {
			remoteError = uploadErr.Error()
			e.alert(t.Name, "Backup of "+t.Name+" was not copied off the server\n"+remoteError)
		} else {
			remote = key
		}
	}
	e.exec(`INSERT INTO backups (database_id, app_id, service, file, size, error, remote, remote_error)
		VALUES (NULLIF($1::bigint, 0), NULLIF($2::bigint, 0), $3, $4, $5, $6, $7, $8)`,
		t.DatabaseID, t.AppID, t.Service, name, size, message, remote, remoteError)
	e.pruneBackups(ctx, t)
	return err
}

// alert records a backup problem and sends it to the notification destination.
func (e *Engine) alert(name, message string) {
	summary, _, _ := strings.Cut(message, "\n")
	e.Activity(0, name, summary)
	if n, ok := e.Notification(context.Background()); ok {
		go func() {
			if err := Send(context.Background(), n.URL, message); err != nil {
				log.Printf("sending notification: %v", err)
			}
		}()
	}
}

func (e *Engine) dump(ctx context.Context, t Target, name string) (int64, error) {
	path := e.BackupPath(t, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return 0, err
	}
	out, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	var problem strings.Builder
	cmd := exec.CommandContext(ctx, "docker", "exec", t.Container, "sh", "-c", t.recipe().dump)
	cmd.Stdout, cmd.Stderr = out, &problem
	if err := cmd.Run(); err != nil {
		out.Close()
		os.Remove(path)
		return 0, fmt.Errorf("backup failed: %s", strings.TrimSpace(problem.String()))
	}
	info, err := out.Stat()
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

// Fetch makes sure a backup file is on this server, downloading the off-server copy if needed.
func (e *Engine) Fetch(ctx context.Context, t Target, file, remote string) (string, error) {
	path := e.BackupPath(t, file)
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	storage, ok := e.Storage(ctx)
	if remote == "" || !ok {
		return "", errors.New("the backup file no longer exists")
	}
	if err := storage.Download(ctx, remote, path); err != nil {
		return "", fmt.Errorf("the copy could not be downloaded: %w", err)
	}
	return path, nil
}

// Pause stops the running services of a Compose application that are not databases, so that nothing
// writes during a restore. The returned function starts them again.
func (e *Engine) Pause(ctx context.Context, appID int64) (func(), error) {
	members, err := e.Members(ctx, appID)
	if err != nil {
		return nil, err
	}
	var paused []string
	resume := func() {
		if len(paused) == 0 {
			return
		}
		if _, err := Output(context.Background(), "docker", append([]string{"start"}, paused...)...); err != nil {
			log.Printf("starting services after a restore: %v", err)
		}
	}
	for _, m := range members {
		if ServiceEngine(m) != "" {
			continue
		}
		if state, _ := Output(ctx, "docker", "inspect", "--format", "{{.State.Running}}", m.Container); state != "true" {
			continue
		}
		if _, err := Output(ctx, "docker", "stop", m.Container); err != nil {
			resume()
			return nil, fmt.Errorf("could not stop %s: %w", m.Name, err)
		}
		paused = append(paused, m.Container)
	}
	return resume, nil
}

// Restore replaces the contents of a database with a backup file.
func (e *Engine) Restore(ctx context.Context, t Target, path string) error {
	in, err := os.Open(path)
	if err != nil {
		return errors.New("the backup file no longer exists")
	}
	defer in.Close()
	cmd := exec.CommandContext(ctx, "docker", "exec", "-i", t.Container, "sh", "-c", t.recipe().restore)
	var problem strings.Builder
	cmd.Stdin, cmd.Stdout, cmd.Stderr = io.Reader(in), io.Discard, &problem
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("restore failed: %s", strings.TrimSpace(problem.String()))
	}
	return nil
}

func (e *Engine) pruneBackups(ctx context.Context, t Target) {
	// Good and failed attempts are counted apart, so that a run of failures never pushes out the last good copies.
	rows, err := e.DB.Query(ctx, `DELETE FROM backups WHERE id IN (
			SELECT id FROM (SELECT id, row_number() OVER (PARTITION BY error='' ORDER BY id DESC) AS n FROM backups
				WHERE database_id IS NOT DISTINCT FROM NULLIF($1::bigint, 0) AND app_id IS NOT DISTINCT FROM NULLIF($2::bigint, 0)
				AND service=$3) ranked WHERE n > $4)
		RETURNING file, remote`, t.DatabaseID, t.AppID, t.Service, keepBackups)
	if err != nil {
		log.Printf("pruning backups: %v", err)
		return
	}
	var old [][2]string
	for rows.Next() {
		var file, remote string
		if rows.Scan(&file, &remote) == nil {
			old = append(old, [2]string{file, remote})
		}
	}
	rows.Close()
	storage, ok := e.Storage(ctx)
	for _, b := range old {
		os.Remove(e.BackupPath(t, b[0]))
		if b[1] != "" && ok {
			if err := storage.Remove(ctx, b[1]); err != nil {
				log.Printf("removing an old off-server backup: %v", err)
			}
		}
	}
}

// due lists what has a daily schedule and no backup in the last day.
func (e *Engine) due(ctx context.Context) ([]Target, error) {
	const recent = `b.created_at > now() - interval '24 hours'`
	rows, err := e.DB.Query(ctx, `SELECT d.id, d.name, d.slug, d.engine FROM databases d
		WHERE d.daily AND NOT EXISTS (SELECT 1 FROM backups b WHERE b.database_id=d.id AND `+recent+`)`)
	if err != nil {
		return nil, err
	}
	var due []Target
	for rows.Next() {
		var d Database
		if err := rows.Scan(&d.ID, &d.Name, &d.Slug, &d.Engine); err != nil {
			rows.Close()
			return nil, err
		}
		due = append(due, d.Target())
	}
	rows.Close()

	rows, err = e.DB.Query(ctx, `SELECT a.id, a.name FROM apps a WHERE a.backup_daily AND NOT a.stopped`)
	if err != nil {
		return nil, err
	}
	type app struct {
		id   int64
		name string
	}
	var apps []app
	for rows.Next() {
		var a app
		if err := rows.Scan(&a.id, &a.name); err != nil {
			rows.Close()
			return nil, err
		}
		apps = append(apps, a)
	}
	rows.Close()
	for _, a := range apps {
		members, err := e.Members(ctx, a.id)
		if err != nil {
			return nil, err
		}
		for _, m := range members {
			if ServiceEngine(m) == "" {
				continue
			}
			var done bool
			err := e.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM backups b WHERE b.app_id=$1 AND b.service=$2 AND `+recent+`)`,
				a.id, m.Name).Scan(&done)
			if err != nil {
				return nil, err
			}
			if !done {
				due = append(due, e.ServiceTarget(a.id, a.name, m))
			}
		}
	}
	return due, nil
}

// Schedule makes the daily backups until ctx ends.
func (e *Engine) Schedule(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	for {
		due, err := e.due(ctx)
		if err != nil && ctx.Err() == nil {
			log.Printf("listing scheduled backups: %v", err)
		}
		for _, t := range due {
			if err := e.Backup(ctx, t); err != nil {
				e.alert(t.Name, "Scheduled backup of "+t.Name+" failed\n"+err.Error())
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
