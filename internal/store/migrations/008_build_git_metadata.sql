ALTER TABLE builds ADD COLUMN git_commit TEXT;
ALTER TABLE builds ADD COLUMN git_dirty INTEGER CHECK (git_dirty IN (0, 1));

PRAGMA user_version = 8;
