-- Usage before this migration was not recorded.
ALTER TABLE upload_tokens ADD COLUMN last_used_at TEXT;

PRAGMA user_version = 6;
