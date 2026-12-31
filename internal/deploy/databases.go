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

type databaseEngine struct {
	image, data, scheme, user, extension string
	port                                 int
	env                                  func(password string) []string
	command                              []string
	// ready, dump and restore are shell commands run inside the container.
	ready, dump, restore string
}

var databaseEngines = map[string]databaseEngine{
	"postgres": {
		image: "postgres:17-alpine", data: "/var/lib/postgresql/data", scheme: "postgres", user: "deplo", port: 5432, extension: "dump",
		env: func(p string) []string {
			return []string{"POSTGRES_USER=deplo", "POSTGRES_PASSWORD=" + p, "POSTGRES_DB=app"}
		},
		ready:   "pg_isready -h 127.0.0.1 -U deplo -d app",
		dump:    "pg_dump -U deplo -Fc app",
		restore: "pg_restore -U deplo -d app --clean --if-exists --no-owner --single-transaction",
	},
	"mysql": {
		image: "mysql:8.4", data: "/var/lib/mysql", scheme: "mysql", user: "deplo", port: 3306, extension: "sql",
		env: func(p string) []string {
			return []string{"MYSQL_USER=deplo", "MYSQL_PASSWORD=" + p, "MYSQL_DATABASE=app", "MYSQL_ROOT_PASSWORD=" + p}
		},
		ready:   `MYSQL_PWD="$MYSQL_PASSWORD" mysql -h 127.0.0.1 -u deplo -e "select 1" app`,
		dump:    `MYSQL_PWD="$MYSQL_PASSWORD" mysqldump -u deplo --single-transaction --no-tablespaces app`,
		restore: `MYSQL_PWD="$MYSQL_PASSWORD" mysql -u deplo app`,
	},
	"redis": {
		image: "redis:7-alpine", data: "/data", scheme: "redis", user: "default", port: 6379, extension: "rdb",
		env:     func(p string) []string { return []string{"REDIS_PASSWORD=" + p, "REDISCLI_AUTH=" + p} },
		command: []string{"sh", "-c", `exec redis-server --appendonly yes --requirepass "$REDIS_PASSWORD"`},
		ready:   "redis-cli ping | grep -q PONG",
		dump:    "redis-cli --rdb /tmp/dump.rdb >&2 && cat /tmp/dump.rdb && rm /tmp/dump.rdb",
	},
}

// Database identifies a managed database.
type Database struct {
	ID                           int64
	Name, Slug, Engine, Password string
}

func (d Database) Container() string { return "deplo-db-" + d.Slug }

func ValidEngine(name string) bool { _, ok := databaseEngines[name]; return ok }

// Restorable reports whether DEPLO can load a backup back into this kind of database.
func Restorable(engine string) bool { return databaseEngines[engine].restore != "" }

// Variables returns values for the names an application reads, such as DB_HOST or DATABASE_URL.
// With no recognised name, the connection string is offered under its usual one.
func (d Database) Variables(names []string) map[string]string {
	engine := databaseEngines[d.Engine]
	name := "app"
	values := map[string]string{}
	for _, n := range names {
		prefix := map[string]string{"postgres": `POSTGRES_?|PG`, "mysql": `MYSQL_`, "redis": `REDIS_`}[d.Engine]
		if d.Engine != "redis" {
			prefix += `|DB_|DATABASE_`
		}
		m := regexp.MustCompile(`^(?:` + prefix + `)(URL|URI|HOST|PORT|USER|USERNAME|PASSWORD|PASS|NAME|DATABASE|DB)$`).FindStringSubmatch(n)
		if m == nil {
			continue
		}
		switch m[1] {
		case "URL", "URI":
			values[n] = d.URL()
		case "HOST":
			values[n] = d.Container()
		case "PORT":
			values[n] = strconv.Itoa(engine.port)
		case "USER", "USERNAME":
			values[n] = engine.user
		case "PASSWORD", "PASS":
			values[n] = d.Password
		default:
			if d.Engine != "redis" {
				values[n] = name
			}
		}
	}
	if len(values) == 0 {
		usual := "DATABASE_URL"
		if d.Engine == "redis" {
			usual = "REDIS_URL"
		}
		values[usual] = d.URL()
	}
	return values
}

// URL is the connection string applications use. The host name only resolves on the shared Docker network.
func (d Database) URL() string {
	e := databaseEngines[d.Engine]
	path := "/app"
	if d.Engine == "redis" {
		path = ""
	}
	return fmt.Sprintf("%s://%s:%s@%s:%d%s", e.scheme, e.user, d.Password, d.Container(), e.port, path)
}

func (e *Engine) CreateDatabase(ctx context.Context, d Database) error {
	if e.Network == "" {
		return errors.New("databases need DEPLO_DOCKER_NETWORK; run DEPLO with Docker Compose")
	}
	engine := databaseEngines[d.Engine]
	file, err := os.CreateTemp("", "deplo-db-env-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	fmt.Fprintln(file, strings.Join(engine.env(d.Password), "\n"))
	if err := file.Close(); err != nil {
		return err
	}
	label := "deplo.db=" + strconv.FormatInt(d.ID, 10)
	volume := d.Container() + "-data"
	if _, err := Output(ctx, "docker", "volume", "create", "--label", label, volume); err != nil {
		return err
	}
	args := []string{"run", "-d", "--name", d.Container(), "--label", label, "--restart", "unless-stopped",
		"--network", e.Network, "--env-file", file.Name(), "-v", volume + ":" + engine.data,
		"--log-opt", "max-size=10m", "--log-opt", "max-file=3", engine.image}
	if _, err := Output(ctx, "docker", append(args, engine.command...)...); err != nil {
		_, _ = Output(context.Background(), "docker", "volume", "rm", volume)
		return fmt.Errorf("could not start the database: %w", err)
	}
	return nil
}

// DatabaseStates reports whether each database container is starting, ready or stopped, keyed by container name.
func (e *Engine) DatabaseStates(ctx context.Context, list []Database) map[string]string {
	states := map[string]string{}
	for _, d := range list {
		state := "stopped"
		running, err := Output(ctx, "docker", "inspect", "--format", "{{.State.Running}}", d.Container())
		if err == nil && running == "true" {
			state = "starting"
			if _, err := Output(ctx, "docker", "exec", d.Container(), "sh", "-c", databaseEngines[d.Engine].ready); err == nil {
				state = "ready"
			}
		}
		states[d.Container()] = state
	}
	return states
}

func (e *Engine) RemoveDatabase(ctx context.Context, d Database) error {
	for _, args := range [][]string{{"rm", "-f", d.Container()}, {"volume", "rm", "-f", d.Container() + "-data"}} {
		if _, err := Output(ctx, "docker", args...); err != nil && !strings.Contains(err.Error(), "No such") {
			return err
		}
	}
	return os.RemoveAll(filepath.Join(e.BackupDir, d.Slug))
}

// Backup dumps a database to a file and records the outcome.
func (e *Engine) Backup(ctx context.Context, d Database) error {
	engine := databaseEngines[d.Engine]
	name := time.Now().UTC().Format("20060102-150405.000") + "." + engine.extension
	size, err := e.dump(ctx, d, engine, name)
	message := ""
	if err != nil {
		message = err.Error()
	}
	e.exec(`INSERT INTO backups (database_id, file, size, error) VALUES ($1, $2, $3, $4)`, d.ID, name, size, message)
	e.pruneBackups(ctx, d)
	return err
}

func (e *Engine) BackupPath(d Database, file string) string {
	return filepath.Join(e.BackupDir, d.Slug, filepath.Base(file))
}

func (e *Engine) dump(ctx context.Context, d Database, engine databaseEngine, name string) (int64, error) {
	path := e.BackupPath(d, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return 0, err
	}
	out, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	var problem strings.Builder
	cmd := exec.CommandContext(ctx, "docker", "exec", d.Container(), "sh", "-c", engine.dump)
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

// Restore replaces the contents of a database with a backup.
func (e *Engine) Restore(ctx context.Context, d Database, file string) error {
	engine := databaseEngines[d.Engine]
	in, err := os.Open(e.BackupPath(d, file))
	if err != nil {
		return errors.New("the backup file no longer exists")
	}
	defer in.Close()
	cmd := exec.CommandContext(ctx, "docker", "exec", "-i", d.Container(), "sh", "-c", engine.restore)
	var problem strings.Builder
	cmd.Stdin, cmd.Stdout, cmd.Stderr = io.Reader(in), io.Discard, &problem
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("restore failed: %s", strings.TrimSpace(problem.String()))
	}
	return nil
}

func (e *Engine) pruneBackups(ctx context.Context, d Database) {
	rows, err := e.DB.Query(ctx, `DELETE FROM backups WHERE database_id=$1 AND id NOT IN (
		SELECT id FROM backups WHERE database_id=$1 ORDER BY id DESC LIMIT $2) RETURNING file`, d.ID, keepBackups)
	if err != nil {
		log.Printf("pruning backups: %v", err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var file string
		if rows.Scan(&file) == nil {
			os.Remove(e.BackupPath(d, file))
		}
	}
}

// Schedule makes the daily backups until ctx ends.
func (e *Engine) Schedule(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	for {
		rows, err := e.DB.Query(ctx, `SELECT d.id, d.name, d.slug, d.engine, d.password FROM databases d WHERE d.daily AND NOT EXISTS (
			SELECT 1 FROM backups b WHERE b.database_id=d.id AND b.created_at > now() - interval '24 hours')`)
		var due []Database
		if err == nil {
			for rows.Next() {
				var d Database
				var sealed string
				if rows.Scan(&d.ID, &d.Name, &d.Slug, &d.Engine, &sealed) == nil {
					d.Password, _ = e.Box.Open(sealed)
					due = append(due, d)
				}
			}
			rows.Close()
		}
		for _, d := range due {
			if err := e.Backup(ctx, d); err != nil {
				e.Activity(0, d.Name, "Scheduled backup failed")
				if n, ok := e.Notification(ctx); ok {
					_ = Send(ctx, n.URL, "Scheduled backup of "+d.Name+" failed\n"+err.Error())
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
