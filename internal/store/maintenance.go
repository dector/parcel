package store

import (
	"context"
	"database/sql"
)

type StoredUpload struct {
	UID, Filename, Path, UploadedAt string
	Lost                            bool
}

// ListStoredUploads includes lost uploads: their paths still belong to them.
func ListStoredUploads(ctx context.Context, db *sql.DB) ([]StoredUpload, error) {
	rows, err := db.QueryContext(ctx, `SELECT uid, original_filename, storage_path, uploaded_at, lost FROM uploads`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var uploads []StoredUpload
	for rows.Next() {
		var upload StoredUpload
		if err := rows.Scan(&upload.UID, &upload.Filename, &upload.Path, &upload.UploadedAt, &upload.Lost); err != nil {
			return nil, err
		}
		uploads = append(uploads, upload)
	}
	return uploads, rows.Err()
}

func MarkUploadLost(ctx context.Context, db *sql.DB, upload StoredUpload) (bool, error) {
	result, err := db.ExecContext(ctx, `
		UPDATE uploads SET lost = 1
		WHERE uid = ? AND storage_path = ? AND uploaded_at = ? AND lost = 0`, upload.UID, upload.Path, upload.UploadedAt)
	if err != nil {
		return false, err
	}
	updated, err := result.RowsAffected()
	return updated == 1, err
}
