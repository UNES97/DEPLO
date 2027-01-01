package deploy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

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
		restore: `u=deplo; d=app; ` + postgresDisconnect + "pg_restore -U deplo -d app --clean --if-exists --no-owner --single-transaction",
	},
	"mysql": {
		image: "mysql:8.4", data: "/var/lib/mysql", scheme: "mysql", user: "deplo", port: 3306, extension: "sql",
		env: func(p string) []string {
			return []string{"MYSQL_USER=deplo", "MYSQL_PASSWORD=" + p, "MYSQL_DATABASE=app", "MYSQL_ROOT_PASSWORD=" + p}
		},
		ready:   `MYSQL_PWD="$MYSQL_PASSWORD" mysql -h 127.0.0.1 -u deplo -e "select 1" app`,
		dump:    `MYSQL_PWD="$MYSQL_PASSWORD" mysqldump -u deplo --single-transaction --no-tablespaces app`,
		restore: `export MYSQL_PWD="$MYSQL_PASSWORD"; c=mysql; u=deplo; db=app; ` + mysqlDisconnect + mysqlRestore + " app",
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
