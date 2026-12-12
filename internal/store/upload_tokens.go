package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
)

// CreateUploadToken returns the secret once. An empty app UID grants access to all apps.
func CreateUploadToken(ctx context.Context, db *sql.DB, appUID string) (string, error) {
	token := "parcel_" + rand.Text()
	hash := sha256.Sum256([]byte(token))
	if _, err := db.ExecContext(ctx, `INSERT INTO upload_tokens (token_hash, app_uid) VALUES (?, NULLIF(?, ''))`, hash[:], appUID); err != nil {
		return "", err
	}
	return token, nil
}

// UploadTokenScope returns the allowed app UID, or an empty string for all apps.
// An unknown token returns sql.ErrNoRows.
func UploadTokenScope(ctx context.Context, db *sql.DB, token string) (string, error) {
	hash := sha256.Sum256([]byte(token))
	var appUID string
	err := db.QueryRowContext(ctx, `SELECT COALESCE(app_uid, '') FROM upload_tokens WHERE token_hash = ?`, hash[:]).Scan(&appUID)
	return appUID, err
}
