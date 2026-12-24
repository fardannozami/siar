-- Jumlah bahan yang dipakai saat mempelajari gaya. Isi DM sendiri tidak disimpan.
ALTER TABLE personas
    ADD COLUMN dms      int NOT NULL DEFAULT 0,
    ADD COLUMN captions int NOT NULL DEFAULT 0,
    DROP COLUMN source;
