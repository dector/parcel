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
	HasAndroid    bool
	FileCount     int
	LatestVersion BuildVersion
}

type AppIdentity struct {
	UID  string `json:"uid"`
	Name string `json:"name"`
}

type ApplicationDetails struct {
	Name, CreatedAt string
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
		SELECT apps.uid, apps.name, EXISTS (
			SELECT 1 FROM app_platforms p WHERE p.app_uid = apps.uid AND p.platform = 'android'
		), (
			SELECT COUNT(*) FROM app_platforms p
			JOIN builds b ON b.app_platform_uid = p.uid
			WHERE p.app_uid = apps.uid
		), COALESCE(builds.version_code, 0),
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
		if err := rows.Scan(&app.UID, &app.Name, &app.HasAndroid, &app.FileCount, &app.LatestVersion.Code, &app.LatestVersion.Name, &app.LatestVersion.UploadedAt); err != nil {
			return nil, err
		}
		apps = append(apps, app)
	}
	return apps, rows.Err()
}

// ListAppIdentities lists all apps for an empty scope, or only the app in scope.
func ListAppIdentities(ctx context.Context, db *sql.DB, scope string) ([]AppIdentity, error) {
	rows, err := db.QueryContext(ctx, `SELECT uid, name FROM apps WHERE ? = '' OR uid = ? ORDER BY name, uid`, scope, scope)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	apps := []AppIdentity{}
	for rows.Next() {
		var app AppIdentity
		if err := rows.Scan(&app.UID, &app.Name); err != nil {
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
	return app, err
}
