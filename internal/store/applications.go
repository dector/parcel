package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"parcel/internal/ids"
)

var ErrPackageExists = errors.New("Android package ID is already registered")

type CatalogApplication struct {
	UID, Name     string
	LatestVersion BuildVersion
}

type ApplicationDetails struct {
	Name, CreatedAt string
	RecentVersions  []BuildVersion
}

type BuildVersion struct {
	Code             int64
	Name, UploadedAt string
}

// CreateApplication saves an app and, if provided, its first Android package together.
func CreateApplication(ctx context.Context, db *sql.DB, name, packageID, label string) (string, error) {
	uid, err := ids.NewUID()
	if err != nil {
		return "", fmt.Errorf("generate application ID: %w", err)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `INSERT INTO apps (uid, name) VALUES (?, ?)`, uid, name); err != nil {
		return "", fmt.Errorf("insert application: %w", err)
	}
	if packageID != "" {
		if label == "" {
			label = packageID
		}
		packageUID, err := ids.NewUID()
		if err != nil {
			return "", fmt.Errorf("generate package ID: %w", err)
		}
		result, err := tx.ExecContext(ctx, `
			INSERT INTO app_platforms (uid, app_uid, platform, name, package_id)
			VALUES (?, ?, 'android', ?, ?)
			ON CONFLICT (platform, package_id) DO NOTHING`, packageUID, uid, label, packageID)
		if err != nil {
			return "", fmt.Errorf("insert Android package: %w", err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return "", err
		}
		if affected == 0 {
			return "", ErrPackageExists
		}
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return uid, nil
}

func ListCatalogApplications(ctx context.Context, db *sql.DB) ([]CatalogApplication, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT apps.uid, apps.name, COALESCE(builds.version_code, 0),
		       COALESCE(builds.version_name, ''), COALESCE(uploads.uploaded_at, '')
		FROM apps
		LEFT JOIN builds ON builds.uid = (
			SELECT b.uid FROM app_platforms p
			JOIN builds b ON b.app_platform_uid = p.uid
			JOIN uploads u ON u.uid = b.upload_uid
			WHERE p.app_uid = apps.uid
			ORDER BY u.uploaded_at DESC, u.rowid DESC
			LIMIT 1
		)
		LEFT JOIN uploads ON uploads.uid = builds.upload_uid
		ORDER BY apps.created_at DESC, apps.uid DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var apps []CatalogApplication
	for rows.Next() {
		var app CatalogApplication
		if err := rows.Scan(&app.UID, &app.Name, &app.LatestVersion.Code, &app.LatestVersion.Name, &app.LatestVersion.UploadedAt); err != nil {
			return nil, err
		}
		apps = append(apps, app)
	}
	return apps, rows.Err()
}

func FindApplication(ctx context.Context, db *sql.DB, uid string) (ApplicationDetails, error) {
	var app ApplicationDetails
	err := db.QueryRowContext(ctx, `SELECT name, created_at FROM apps WHERE uid = ?`, uid).
		Scan(&app.Name, &app.CreatedAt)
	if err != nil {
		return ApplicationDetails{}, err
	}

	app.RecentVersions, err = listRecentVersions(ctx, db, uid)
	if err != nil {
		return ApplicationDetails{}, fmt.Errorf("list recent versions: %w", err)
	}
	return app, nil
}

func listRecentVersions(ctx context.Context, db *sql.DB, uid string) ([]BuildVersion, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT builds.version_code, COALESCE(builds.version_name, ''), MAX(uploads.uploaded_at)
		FROM app_platforms
		JOIN builds ON builds.app_platform_uid = app_platforms.uid
		JOIN uploads ON uploads.uid = builds.upload_uid
		WHERE app_platforms.app_uid = ?
		GROUP BY builds.version_code, COALESCE(builds.version_name, '')
		ORDER BY MAX(uploads.uploaded_at) DESC, MAX(uploads.rowid) DESC
		LIMIT 10`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var versions []BuildVersion
	for rows.Next() {
		var version BuildVersion
		if err := rows.Scan(&version.Code, &version.Name, &version.UploadedAt); err != nil {
			return nil, err
		}
		versions = append(versions, version)
	}
	return versions, rows.Err()
}
