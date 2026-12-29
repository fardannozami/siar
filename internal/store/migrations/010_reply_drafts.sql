-- Balasan AI menunggu persetujuan pengguna, kecuali aturannya memilih kirim otomatis.
ALTER TABLE auto_replies ADD COLUMN auto_send boolean NOT NULL DEFAULT false;
UPDATE auto_replies SET auto_send = true WHERE ai; -- aturan lama tetap bekerja seperti saat dibuat

ALTER TABLE auto_reply_log
    ADD COLUMN dm_text text NOT NULL DEFAULT '', -- DM yang ikut menunggu persetujuan
    ADD COLUMN caption text NOT NULL DEFAULT '', -- konteks untuk menilai dan menulis ulang draf
    DROP CONSTRAINT auto_reply_log_status_check,
    ADD CONSTRAINT auto_reply_log_status_check
        CHECK (status IN ('sending', 'retry', 'sent', 'failed', 'uncertain', 'skipped', 'pending', 'dismissed', 'expired'));
CREATE INDEX auto_reply_log_pending ON auto_reply_log (channel_id, created_at) WHERE status = 'pending';
