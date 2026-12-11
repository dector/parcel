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
	UID, Name    string
	PackageCount int
	PackageID    string // Shown in the catalog when the app has one package.
}

type ApplicationDetails struct {
	Name, CreatedAt string
	Packages        []AndroidPackage
	RecentUploads   []RecentUpload
}

type AndroidPackage struct {
	Name, PackageID string
}

type RecentUpload struct {
	Filename, UploadedAt string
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
		SELECT apps.uid, apps.name, COUNT(app_platforms.uid), COALESCE(MIN(app_platforms.package_id), '')
		FROM apps
		LEFT JOIN app_platforms ON app_platforms.app_uid = apps.uid AND app_platforms.platform = 'android'
		GROUP BY apps.uid
		ORDER BY apps.created_at DESC, apps.uid DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var apps []CatalogApplication
	for rows.Next() {
		var app CatalogApplication
		if err := rows.Scan(&app.UID, &app.Name, &app.PackageCount, &app.PackageID); err != nil {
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

	app.Packages, err = listPackages(ctx, db, uid)
	if err != nil {
		return ApplicationDetails{}, fmt.Errorf("list Android packages: %w", err)
	}
	app.RecentUploads, err = listRecentUploads(ctx, db, uid)
	if err != nil {
		return ApplicationDetails{}, fmt.Errorf("list recent uploads: %w", err)
	}
	return app, nil
}

func listPackages(ctx context.Context, db *sql.DB, uid string) ([]AndroidPackage, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT name, package_id FROM app_platforms
		WHERE app_uid = ? AND platform = 'android'
		ORDER BY name, package_id`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var packages []AndroidPackage
	for rows.Next() {
		var pkg AndroidPackage
		if err := rows.Scan(&pkg.Name, &pkg.PackageID); err != nil {
			return nil, err
		}
		packages = append(packages, pkg)
	}
	return packages, rows.Err()
}

func listRecentUploads(ctx context.Context, db *sql.DB, uid string) ([]RecentUpload, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT uploads.original_filename, uploads.uploaded_at
		FROM app_platforms
		JOIN builds ON builds.app_platform_uid = app_platforms.uid
		JOIN uploads ON uploads.uid = builds.upload_uid
		WHERE app_platforms.app_uid = ?
		ORDER BY uploads.uploaded_at DESC, uploads.uid DESC
		LIMIT 10`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var uploads []RecentUpload
	for rows.Next() {
		var upload RecentUpload
		if err := rows.Scan(&upload.Filename, &upload.UploadedAt); err != nil {
			return nil, err
		}
		uploads = append(uploads, upload)
	}
	return uploads, rows.Err()
}
