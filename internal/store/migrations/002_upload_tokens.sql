CREATE TABLE upload_tokens (
    token_hash BLOB NOT NULL PRIMARY KEY CHECK (length(token_hash) = 32),
    app_uid TEXT REFERENCES apps(uid) ON DELETE CASCADE
) STRICT;

PRAGMA user_version = 2;
