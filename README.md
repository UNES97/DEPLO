# DEPLO

Self-hosted deployments from a Git repository or a Docker image.

## What works today

**Deploying**
- Smart setup: reads the repository first, fills in the port, lists the variables the code uses and offers to create its database
- A failure doctor that names the cause (wrong port, missing variable, no database, out of memory) with a one-step fix
- Public Git repositories over HTTPS, and private GitHub repositories with an access token
- Builds from your Dockerfile, or without one for Node.js, Next.js, Nuxt, Vite and other front ends, Python (FastAPI, Flask,
  Django, Streamlit), Go and static sites
- Ready-made Docker images and 20 one-click services
- Docker Compose projects: every service on a private network, with one of them receiving visitors
- Deploy on push and pull request previews, through a GitHub webhook
- Live build logs, cancellation, rollback, restart, stop and start
- A new version receives traffic only after it passes a health check

**Running**
- Persistent storage folders that survive deployments
- PostgreSQL, MySQL and Redis, with manual or daily backups, optional copies to S3-compatible storage, and restore
  (Redis: download only)
- Stable `http://<app>.localhost:8081` addresses, plus custom domains with automatic HTTPS
- Notifications by Slack, Discord, Telegram or email
- Memory limits, encrypted environment variables, runtime logs and an activity history
- A dashboard with an hour of CPU and memory history for every application, Compose service and database
- A server map showing which applications visitors reach and which databases each one uses
- A terminal in the browser for every application, Compose service and database

Not built yet: scheduled tasks, multiple servers, teams and a public API.

## Docker Compose

DEPLO finds `compose.yaml` or `docker-compose.yml` at the root of a repository; for a file in a subfolder, enter its path
under Advanced settings. It never runs `docker compose` on your file. It reads the file and creates the containers itself,
so a repository cannot take control of the server.

- Supported: `image`, `build` (context, Dockerfile, target, args), `command`, `entrypoint`, `environment`, `env_file`,
  `volumes`, `ports` and `expose`, `depends_on`, `healthcheck`, `user`, `working_dir`, and secrets or configs from files
- Refused: privileged mode, added capabilities, devices, host networking or namespaces, mounts of server folders,
  `extends`, `include` and build contexts outside the repository
- Ignored: published host ports, custom networks, restart policies, resource limits and optional profiles
- Variables for `${NAME}` come from the repository's `.env` file and from Environment in DEPLO. Saved variables also reach
  the web service and every service built from the repository
- Services that only use an image, such as databases, keep running between releases until their definition changes
- Files and folders mounted from the repository are copied into the container before it starts
- Compose releases cannot be rolled back
- PostgreSQL, MySQL, MariaDB, MongoDB and Redis services using the official images can be backed up from the app's
  Backups tab. Other volumes are not backed up

## Backups

Managed databases and Compose database services are dumped by hand or once a day, and the newest 7 are kept. Connect an
S3-compatible bucket under Settings (Amazon S3, Cloudflare R2, Backblaze B2, MinIO) to copy each one off the server.

A restore closes open database connections first, and pauses the other services of a Compose app while it runs. Redis
backups can only be downloaded. Deleting an app or database removes its backups on this server; the copies in the bucket
stay. Keep `DEPLO_SECRET_KEY` somewhere safe, outside the server.

## Run it

Requires Docker with Compose.

```sh
cp .env.example .env      # then set DEPLO_SECRET_KEY
docker compose up -d --build
docker compose logs deplo # shows the setup token on first run
```

Open <http://localhost:8080>.

## Put it on a server

Custom domains, HTTPS and GitHub webhooks need a server with a public IP and ports 80 and 443 free.
Set `DEPLO_ACME_EMAIL`, `DEPLO_PANEL_DOMAIN` and `DEPLO_PUBLIC_IP` in `.env`, point the panel domain at the server, then:

```sh
docker compose -f compose.yaml -f compose.https.yaml up -d --build
```

Certificates come from Let's Encrypt, which means accepting its terms of service.

## Security

DEPLO mounts the Docker socket, and building a repository runs its code. Anyone who can sign in effectively has root on the host.
Deploy only code and images you trust. By default both ports listen on `127.0.0.1`. Setting `DEPLO_PANEL_DOMAIN` puts the
sign-in page on the internet: use a long, unique password.

Applications and databases share one Docker network, so any application can try to connect to any database (they still need
its password). Pull requests from forks are never built. Backups stay on this server unless you connect off-server storage.
The terminal gives a shell inside a container, so anyone who can sign in can read what the container holds.

## Configuration

| Variable | Default | Purpose |
| --- | --- | --- |
| `DEPLO_SECRET_KEY` | required | Encrypts variables, tokens and database passwords |
| `DATABASE_URL` | local `deplo` database | PostgreSQL connection |
| `DEPLO_SETUP_TOKEN` | random, logged | Protects account creation |
| `DEPLO_ADDR` | `127.0.0.1:8080` | Control panel address |
| `DEPLO_PROXY_ADDR` | `127.0.0.1:8081` | Application proxy address |
| `DEPLO_BASE_DOMAIN` | `localhost` | Applications are served on subdomains of this |
| `DEPLO_APP_URL` | from the two above | Public address pattern containing `{slug}` |
| `DEPLO_DOCKER_NETWORK` | empty | Network shared with applications; required for databases |
| `DEPLO_BACKUP_DIR` | `backups` | Where database backups are written |
| `DEPLO_ACME_EMAIL` | empty | Turns on HTTPS with automatic certificates |
| `DEPLO_HTTP_ADDR`, `DEPLO_HTTPS_ADDR` | `:8880`, `:8443` | Listeners used when HTTPS is on |
| `DEPLO_CERT_DIR` | `certificates` | Certificate cache |
| `DEPLO_PANEL_DOMAIN` | empty | Serves DEPLO itself on this domain |
| `DEPLO_PUBLIC_IP` | empty | Used to check that a domain's DNS points here |

## Develop

Requires Go 1.26+, Node 24+, Git, Docker and PostgreSQL.

```sh
cd web && npm ci && npm run build && cd ..   # the Go binary embeds web/dist
go test ./...
DEPLO_SECRET_KEY=<32+ characters> go run ./cmd/deplo
```

The deployment engine tests need a PostgreSQL database and are skipped without one. They use a throwaway
schema, and stand-ins for `git` and `docker`:

```sh
DEPLO_TEST_DATABASE_URL=postgres://user:password@localhost:5432/dbname?sslmode=disable go test ./...
```

For UI work, run `npm run dev` in `web/`. It proxies `/api` to port 8080.
