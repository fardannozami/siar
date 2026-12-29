-- Video yang sudah lama terbit diganti gambar pratinjau supaya disk tidak penuh.
ALTER TABLE media ADD COLUMN archived_at timestamptz;
CREATE INDEX post_media_media ON post_media (media_id);
