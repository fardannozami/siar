ALTER TABLE channels
    ADD COLUMN scopes           text NOT NULL DEFAULT '', -- izin yang diberikan, dipisah koma
    ADD COLUMN reply_checked_at timestamptz,
    ADD COLUMN reply_error      text NOT NULL DEFAULT '';

CREATE TABLE auto_replies (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    channel_id      uuid NOT NULL REFERENCES channels ON DELETE CASCADE,
    match           text NOT NULL CHECK (match IN ('word', 'exact', 'any')),
    keywords        text[] NOT NULL DEFAULT '{}',
    media_id        text NOT NULL DEFAULT '', -- ID post di platform; kosong = semua post
    media_label     text NOT NULL DEFAULT '',
    comment_replies text[] NOT NULL DEFAULT '{}', -- dipilih acak
    dm_text         text NOT NULL DEFAULT '',
    enabled         boolean NOT NULL DEFAULT true,
    active_since    timestamptz NOT NULL DEFAULT date_trunc('second', now()), -- komentar lebih lama diabaikan
    created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX auto_replies_channel ON auto_replies (channel_id) WHERE enabled;

-- Satu baris per komentar yang ditangani, dibuat SEBELUM balasan dikirim supaya tidak ada balasan ganda.
CREATE TABLE auto_reply_log (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    rule_id      uuid REFERENCES auto_replies ON DELETE SET NULL,
    channel_id   uuid NOT NULL REFERENCES channels ON DELETE CASCADE,
    media_id     text NOT NULL,
    comment_id   text NOT NULL,
    author       text NOT NULL,
    comment_text text NOT NULL,
    status       text NOT NULL DEFAULT 'sending'
                 CHECK (status IN ('sending', 'retry', 'sent', 'failed', 'uncertain')),
    replied      boolean NOT NULL DEFAULT false,
    dm_sent      boolean NOT NULL DEFAULT false,
    attempts     int NOT NULL DEFAULT 0,
    error        text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (channel_id, comment_id)
);
CREATE INDEX auto_reply_log_recent ON auto_reply_log (channel_id, created_at DESC);
CREATE INDEX auto_reply_log_author ON auto_reply_log (rule_id, media_id, author);
