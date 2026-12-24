-- Balasan komentar yang ditulis AI, dengan gaya bicara per kanal.
ALTER TABLE auto_replies ADD COLUMN ai boolean NOT NULL DEFAULT false;

ALTER TABLE auto_reply_log
    ADD COLUMN ai         boolean NOT NULL DEFAULT false,
    ADD COLUMN reply_text text NOT NULL DEFAULT '', -- balasan yang ditulis, dipakai lagi saat mengulang
    DROP CONSTRAINT auto_reply_log_status_check,
    ADD CONSTRAINT auto_reply_log_status_check
        CHECK (status IN ('sending', 'retry', 'sent', 'failed', 'uncertain', 'skipped'));

CREATE TABLE personas (
    channel_id uuid PRIMARY KEY REFERENCES channels ON DELETE CASCADE,
    custom     boolean NOT NULL DEFAULT false, -- true = pakai persona, false = pakai learned
    persona    text NOT NULL DEFAULT '',
    facts      text NOT NULL DEFAULT '', -- hal yang boleh disebut AI
    pasted     text[] NOT NULL DEFAULT '{}', -- contoh balasan yang ditempel pengguna
    learned    text NOT NULL DEFAULT '', -- gaya yang dipelajari
    examples   jsonb NOT NULL DEFAULT '[]', -- balasan asli pengguna dari platform
    source     text NOT NULL DEFAULT '', -- replies | captions | none
    learned_at timestamptz
);
