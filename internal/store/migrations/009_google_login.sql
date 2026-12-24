-- ID akun Google yang dipakai masuk. Akun yang dibuat lewat Google punya password_hash kosong.
ALTER TABLE users ADD COLUMN google_id text UNIQUE CHECK (google_id <> '');
