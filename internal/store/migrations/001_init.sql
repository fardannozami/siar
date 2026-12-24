CREATE TABLE users (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email         text NOT NULL UNIQUE,
    name          text NOT NULL,
    password_hash text NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE sessions (
    token_hash bytea PRIMARY KEY,
    user_id    uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);

CREATE TABLE oauth_states (
    state_hash bytea PRIMARY KEY,
    user_id    uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    provider   text NOT NULL,
    expires_at timestamptz NOT NULL
);

CREATE TABLE channels (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id          uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    provider         text NOT NULL,
    external_id      text NOT NULL,
    name             text NOT NULL,
    username         text NOT NULL DEFAULT '',
    avatar_url       text NOT NULL DEFAULT '',
    access_token     bytea,
    refresh_token    bytea,
    token_expires_at timestamptz,
    token_updated_at timestamptz NOT NULL DEFAULT now(),
    status           text NOT NULL DEFAULT 'active'
                     CHECK (status IN ('active', 'needs_reconnect', 'disconnected')),
    created_at       timestamptz NOT NULL DEFAULT now(),
    UNIQUE (user_id, provider, external_id)
);

CREATE TABLE media (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    filename    text NOT NULL,
    path        text NOT NULL,
    mime        text NOT NULL,
    size        bigint NOT NULL,
    width       int NOT NULL DEFAULT 0,
    height      int NOT NULL DEFAULT 0,
    duration_ms bigint NOT NULL DEFAULT 0,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX media_user ON media (user_id, created_at DESC);

CREATE TABLE posts (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    content      text NOT NULL DEFAULT '',
    scheduled_at timestamptz NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX posts_user_schedule ON posts (user_id, scheduled_at);

CREATE TABLE post_media (
    post_id  uuid NOT NULL REFERENCES posts ON DELETE CASCADE,
    media_id uuid NOT NULL REFERENCES media ON DELETE RESTRICT,
    position int NOT NULL,
    PRIMARY KEY (post_id, position)
);

-- Satu baris per kanal tujuan; sekaligus menjadi antrean pekerjaan worker.
CREATE TABLE post_targets (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    post_id      uuid NOT NULL REFERENCES posts ON DELETE CASCADE,
    channel_id   uuid NOT NULL REFERENCES channels ON DELETE CASCADE,
    content      text, -- NULL = pakai posts.content
    settings     jsonb NOT NULL DEFAULT '{}',
    status       text NOT NULL DEFAULT 'draft'
                 CHECK (status IN ('draft', 'scheduled', 'publishing', 'published', 'failed', 'uncertain')),
    state        jsonb NOT NULL DEFAULT '{}', -- checkpoint provider
    attempts     int NOT NULL DEFAULT 0,
    next_run_at  timestamptz,
    lock_token   uuid,
    locked_until timestamptz,
    started_at   timestamptz,
    published_at timestamptz,
    external_id  text NOT NULL DEFAULT '',
    url          text NOT NULL DEFAULT '',
    error        text NOT NULL DEFAULT '',
    UNIQUE (post_id, channel_id)
);
CREATE INDEX post_targets_due ON post_targets (next_run_at) WHERE status IN ('scheduled', 'publishing');
