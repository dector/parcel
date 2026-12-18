package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"parcel/internal/ids"
)

var ErrPackageNotRegistered = errors.New("Android package ID is not registered")

type BuildMetadata struct {
	ReleaseNotes string
	GitCommit    string
	GitDirty     *bool
}

// APKUpload describes an APK file already saved by the caller.
type APKUpload struct {
	BuildMetadata
	UID, AppUID, PackageID, PackageLabel, VersionName, OriginalFilename, StoragePath, SHA256 string
	VersionCode, SizeBytes                                                                   int64
	RequireRegisteredPackage                                                                 bool
}

// AndroidPackageOwner returns the owning app UID, or an empty string if unregistered.
func AndroidPackageOwner(ctx context.Context, db *sql.DB, packageID string) (string, error) {
	var appUID string
	err := db.QueryRowContext(ctx, `
		SELECT app_uid FROM app_platforms WHERE platform = 'android' AND package_id = ?`, packageID).
		Scan(&appUID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("look up Android package owner: %w", err)
	}
	return appUID, nil
}

// SaveAPK records the package, upload, and build atomically. The caller manages the file.
func SaveAPK(ctx context.Context, db *sql.DB, upload APKUpload) error {
	packageUID, err := ids.NewUID()
	if err != nil {
		return fmt.Errorf("generate package ID: %w", err)
	}
	buildUID, err := ids.NewUID()
	if err != nil {
		return fmt.Errorf("generate build ID: %w", err)
	}
	label := upload.PackageLabel
	if strings.TrimSpace(label) == "" {
		label = upload.PackageID
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin APK save: %w", err)
	}
	defer tx.Rollback()

	// Write first to acquire SQLite's writer lock before reading package ownership.
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO uploads (uid, original_filename, storage_path, size_bytes, sha256)
		VALUES (?, ?, ?, ?, ?)`, upload.UID, upload.OriginalFilename, upload.StoragePath, upload.SizeBytes, upload.SHA256); err != nil {
		return fmt.Errorf("insert APK upload: %w", err)
	}
	if !upload.RequireRegisteredPackage {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO app_platforms (uid, app_uid, platform, name, package_id)
			VALUES (?, ?, 'android', ?, ?)
			ON CONFLICT (platform, package_id) DO NOTHING`, packageUID, upload.AppUID, label, upload.PackageID); err != nil {
			return fmt.Errorf("register Android package: %w", err)
		}
	}
	var owner string
	if err := tx.QueryRowContext(ctx, `
		SELECT uid, app_uid FROM app_platforms WHERE platform = 'android' AND package_id = ?`, upload.PackageID).
		Scan(&packageUID, &owner); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrPackageNotRegistered
		}
		return fmt.Errorf("read Android package: %w", err)
	}
	if owner != upload.AppUID {
		return ErrPackageExists
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO builds (uid, app_platform_uid, upload_uid, version_code, version_name, release_notes, git_commit, git_dirty)
		VALUES (?, ?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), ?)`, buildUID, packageUID, upload.UID,
		upload.VersionCode, upload.VersionName, upload.ReleaseNotes, upload.GitCommit, upload.GitDirty); err != nil {
		return fmt.Errorf("insert APK build: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit APK save: %w", err)
	}
	return nil
}
