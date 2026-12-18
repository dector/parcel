package store

import (
	"context"
	"database/sql"
	"fmt"
)

const uploadsPageSize = 10

type ApplicationUpload struct {
	UID, Filename string
	SizeBytes     int64
	Lost          bool
	Version       BuildVersion
}

type UploadDetails struct {
	ApplicationUpload
	BuildMetadata
	AppName, PackageLabel, PackageID, StoragePath string
}

const applicationUploadsFrom = `
	FROM app_platforms p
	JOIN builds b ON b.app_platform_uid = p.uid
	JOIN uploads u ON u.uid = b.upload_uid
	WHERE p.app_uid = ?`

// ListApplicationUploads returns one page and the cursor for the next older page, if any.
func ListApplicationUploads(ctx context.Context, db *sql.DB, appUID, beforeUID string) ([]ApplicationUpload, string, error) {
	query := `SELECT u.uid, u.original_filename, u.size_bytes, b.version_code, COALESCE(b.version_name, ''), u.uploaded_at, u.lost` + applicationUploadsFrom
	args := []any{appUID}
	if beforeUID != "" {
		var uploadedAt string
		var rowID int64
		err := db.QueryRowContext(ctx, `SELECT u.uploaded_at, u.rowid`+applicationUploadsFrom+` AND u.uid = ?`, appUID, beforeUID).
			Scan(&uploadedAt, &rowID)
		if err != nil {
			return nil, "", fmt.Errorf("find upload cursor: %w", err)
		}
		query += ` AND (u.uploaded_at, u.rowid) < (?, ?)`
		args = append(args, uploadedAt, rowID)
	}
	query += ` ORDER BY u.uploaded_at DESC, u.rowid DESC LIMIT ?`
	rows, err := db.QueryContext(ctx, query, append(args, uploadsPageSize+1)...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var uploads []ApplicationUpload
	for rows.Next() {
		var upload ApplicationUpload
		v := &upload.Version
		if err := rows.Scan(&upload.UID, &upload.Filename, &upload.SizeBytes, &v.Code, &v.Name, &v.UploadedAt, &upload.Lost); err != nil {
			return nil, "", err
		}
		uploads = append(uploads, upload)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	if len(uploads) > uploadsPageSize {
		return uploads[:uploadsPageSize], uploads[uploadsPageSize-1].UID, nil
	}
	return uploads, "", nil
}

func FindApplicationUpload(ctx context.Context, db *sql.DB, appUID, uploadUID string) (UploadDetails, error) {
	var upload UploadDetails
	v := &upload.Version
	err := db.QueryRowContext(ctx, `
		SELECT u.uid, u.original_filename, b.version_code, COALESCE(b.version_name, ''),
		       u.uploaded_at, apps.name, p.name, p.package_id, u.size_bytes, u.storage_path, u.lost,
		       COALESCE(b.release_notes, ''), COALESCE(b.git_commit, ''), b.git_dirty
		FROM app_platforms p
		JOIN apps ON apps.uid = p.app_uid
		JOIN builds b ON b.app_platform_uid = p.uid
		JOIN uploads u ON u.uid = b.upload_uid
		WHERE p.app_uid = ? AND u.uid = ?`, appUID, uploadUID).
		Scan(&upload.UID, &upload.Filename, &v.Code, &v.Name, &v.UploadedAt,
			&upload.AppName, &upload.PackageLabel, &upload.PackageID, &upload.SizeBytes, &upload.StoragePath, &upload.Lost,
			&upload.ReleaseNotes, &upload.GitCommit, &upload.GitDirty)
	return upload, err
}
