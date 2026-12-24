-- Layanan AI milik tiap pengguna (bring your own key).
CREATE TABLE ai_settings (
    user_id  uuid PRIMARY KEY REFERENCES users ON DELETE CASCADE,
    provider text NOT NULL,
    base_url text NOT NULL DEFAULT '', -- hanya untuk provider "other"
    model    text NOT NULL DEFAULT '',
    api_key  bytea -- terenkripsi
);
