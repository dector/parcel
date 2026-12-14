-- The creation time of existing tokens was not recorded.
ALTER TABLE upload_tokens ADD COLUMN created_at TEXT;

PRAGMA user_version = 5;
