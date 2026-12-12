ALTER TABLE upload_tokens RENAME TO upload_tokens_old;

CREATE TABLE upload_tokens (
    token_hash BLOB NOT NULL PRIMARY KEY CHECK (length(token_hash) = 32),
    app_uid TEXT REFERENCES apps(uid) ON DELETE CASCADE,
    uid TEXT NOT NULL UNIQUE DEFAULT (lower(hex(randomblob(8))))
) STRICT;

INSERT INTO upload_tokens (token_hash, app_uid)
SELECT token_hash, app_uid FROM upload_tokens_old;

DROP TABLE upload_tokens_old;

PRAGMA user_version = 3;
