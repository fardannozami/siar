-- ID pengguna khusus aplikasi dari penukaran token. Meta memakainya saat mengabari
-- izin dicabut atau data diminta dihapus; di Instagram nilainya beda dengan external_id.
ALTER TABLE channels ADD COLUMN scoped_id text NOT NULL DEFAULT '';

-- Bukti permintaan penghapusan data dari platform, tanpa data pribadi.
CREATE TABLE deletion_requests (
    code       text PRIMARY KEY,
    found      boolean NOT NULL, -- false = akunnya tidak ditemukan
    created_at timestamptz NOT NULL DEFAULT now()
);
