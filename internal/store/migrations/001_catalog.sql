CREATE TABLE apps (
    uid TEXT NOT NULL PRIMARY KEY,
    name TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    icon_svg TEXT
) STRICT;

CREATE TABLE app_platforms (
    uid TEXT NOT NULL PRIMARY KEY,
    app_uid TEXT NOT NULL REFERENCES apps(uid),
    platform TEXT NOT NULL CHECK (platform IN ('android')),
    name TEXT NOT NULL,
    package_id TEXT NOT NULL,
    UNIQUE (platform, package_id)
) STRICT;

CREATE INDEX app_platforms_app_uid ON app_platforms(app_uid);

CREATE TABLE uploads (
    uid TEXT NOT NULL PRIMARY KEY,
    original_filename TEXT NOT NULL,
    storage_path TEXT NOT NULL UNIQUE,
    size_bytes INTEGER NOT NULL CHECK (size_bytes > 0),
    sha256 TEXT NOT NULL,
    uploaded_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
) STRICT;

CREATE TABLE builds (
    uid TEXT NOT NULL PRIMARY KEY,
    app_platform_uid TEXT NOT NULL REFERENCES app_platforms(uid),
    upload_uid TEXT NOT NULL UNIQUE REFERENCES uploads(uid),
    version_code INTEGER NOT NULL CHECK (version_code > 0),
    version_name TEXT,
    release_notes TEXT,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
) STRICT;

CREATE INDEX builds_platform_created_at ON builds(app_platform_uid, created_at);

PRAGMA user_version = 1;
