# DEPLO

Self-hosted deployments for applications that have a Dockerfile.

## What works today

- One administrator account
- Public Git repositories over HTTPS, and private GitHub repositories with an access token
- Manual deployments with live build logs, cancellation and rollback
- A new version receives traffic only after it passes a health check
- A memory limit and health check timeout for each application
- Automatic image cleanup: the last 5 successful versions stay available for rollback
- Stable `http://<app>.localhost:8081` addresses
- Encrypted environment variables, runtime logs, resource usage and an activity history
- A command menu and keyboard shortcuts, light and dark themes, searchable logs and `.env` import

Not built yet: projects, managed databases, multiple servers, custom domains, TLS and deploy-on-push.

## Run it

Requires Docker with Compose.

```sh
cp .env.example .env      # then set DEPLO_SECRET_KEY
docker compose up -d --build
docker compose logs deplo # shows the setup token on first run
```

Open <http://localhost:8080>.

## Security

DEPLO mounts the Docker socket, and building a repository runs its code. Anyone who can sign in effectively has root on the host.
Deploy only code you trust. Both ports listen on `127.0.0.1`; put a TLS reverse proxy in front before exposing DEPLO to a network.
Deployed applications share one Docker network and can reach each other and DEPLO.

## Configuration

| Variable | Default | Purpose |
| --- | --- | --- |
| `DEPLO_SECRET_KEY` | required | Encrypts variables and tokens |
| `DATABASE_URL` | local `deplo` database | PostgreSQL connection |
| `DEPLO_SETUP_TOKEN` | random, logged | Protects account creation |
| `DEPLO_ADDR` | `127.0.0.1:8080` | Control panel address |
| `DEPLO_PROXY_ADDR` | `127.0.0.1:8081` | Application proxy address |
| `DEPLO_BASE_DOMAIN` | `localhost` | Applications are served on subdomains of this |
| `DEPLO_APP_URL` | from the two above | Public address pattern containing `{slug}` |
| `DEPLO_DOCKER_NETWORK` | empty | Network shared with applications when DEPLO runs in a container |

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
