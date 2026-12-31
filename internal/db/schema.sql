CREATE TABLE IF NOT EXISTS admin (
    id            int PRIMARY KEY CHECK (id = 1),
    email         text NOT NULL,
    password_hash text NOT NULL
);

CREATE TABLE IF NOT EXISTS sessions (
    token_hash text PRIMARY KEY,
    expires_at timestamptz NOT NULL
);

CREATE TABLE IF NOT EXISTS settings (
    key   text PRIMARY KEY,
    value text NOT NULL
);

CREATE TABLE IF NOT EXISTS apps (
    id                    bigserial PRIMARY KEY,
    name                  text NOT NULL,
    slug                  text NOT NULL UNIQUE,
    repo_url              text NOT NULL,
    branch                text NOT NULL DEFAULT '',
    dockerfile            text NOT NULL DEFAULT 'Dockerfile',
    port                  int  NOT NULL,
    health_path           text NOT NULL DEFAULT '/',
    env                   text NOT NULL DEFAULT '',
    current_deployment_id bigint,
    created_at            timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS deployments (
    id             bigserial PRIMARY KEY,
    app_id         bigint NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    status         text NOT NULL DEFAULT 'queued',
    trigger        text NOT NULL DEFAULT 'manual',
    commit_sha     text NOT NULL DEFAULT '',
    commit_message text NOT NULL DEFAULT '',
    image          text NOT NULL DEFAULT '',
    container      text NOT NULL DEFAULT '',
    port           int  NOT NULL DEFAULT 0,
    error          text NOT NULL DEFAULT '',
    hint           text NOT NULL DEFAULT '',
    created_at     timestamptz NOT NULL DEFAULT now(),
    started_at     timestamptz,
    finished_at    timestamptz
);

-- At most one deployment per application may be in progress.
CREATE UNIQUE INDEX IF NOT EXISTS deployments_one_active
    ON deployments (app_id) WHERE status IN ('queued', 'building', 'deploying');

CREATE TABLE IF NOT EXISTS logs (
    id            bigserial PRIMARY KEY,
    deployment_id bigint NOT NULL REFERENCES deployments(id) ON DELETE CASCADE,
    line          text NOT NULL
);
CREATE INDEX IF NOT EXISTS logs_deployment ON logs (deployment_id, id);

-- Columns added after the first release, for databases that already exist.
ALTER TABLE apps ADD COLUMN IF NOT EXISTS memory_mb int NOT NULL DEFAULT 512;
ALTER TABLE apps ADD COLUMN IF NOT EXISTS health_timeout int NOT NULL DEFAULT 60;
ALTER TABLE deployments ADD COLUMN IF NOT EXISTS image_removed boolean NOT NULL DEFAULT false;

CREATE TABLE IF NOT EXISTS activity (
    id       bigserial PRIMARY KEY,
    app_id   bigint REFERENCES apps(id) ON DELETE SET NULL,
    app_name text NOT NULL DEFAULT '',
    message  text NOT NULL,
    at       timestamptz NOT NULL DEFAULT now()
);
