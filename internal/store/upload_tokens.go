package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
)

type UploadToken struct {
	UID, AppUID, AppName, CreatedAt, LastUsedAt string
}

// CreateUploadToken returns the public ID and the secret once. An empty app UID grants access to all apps.
func CreateUploadToken(ctx context.Context, db *sql.DB, appUID string) (uid, secret string, err error) {
	secret = "parcel_" + rand.Text()
	hash := sha256.Sum256([]byte(secret))
	err = db.QueryRowContext(ctx, `
		INSERT INTO upload_tokens (token_hash, app_uid, created_at)
		VALUES (?, NULLIF(?, ''), strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
		RETURNING uid`, hash[:], appUID).Scan(&uid)
	if err != nil {
		return "", "", err
	}
	return uid, secret, nil
}

const uploadTokenDetails = `
	SELECT t.uid, COALESCE(t.app_uid, ''), COALESCE(a.name, ''), COALESCE(t.created_at, ''), COALESCE(t.last_used_at, '')
	FROM upload_tokens t LEFT JOIN apps a ON t.app_uid = a.uid`

// CountAppUploadTokens counts tokens scoped to the app, excluding Global tokens.
func CountAppUploadTokens(ctx context.Context, db *sql.DB, appUID string) (int, error) {
	var count int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM upload_tokens WHERE app_uid = ?`, appUID).Scan(&count)
	return count, err
}

// ListUploadTokens lists all tokens when appUID is empty, or only tokens scoped to that app.
func ListUploadTokens(ctx context.Context, db *sql.DB, appUID string) ([]UploadToken, error) {
	rows, err := db.QueryContext(ctx, uploadTokenDetails+` WHERE (? = '' OR t.app_uid = ?) ORDER BY t.rowid DESC`, appUID, appUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tokens []UploadToken
	for rows.Next() {
		var token UploadToken
		if err := rows.Scan(&token.UID, &token.AppUID, &token.AppName, &token.CreatedAt, &token.LastUsedAt); err != nil {
			return nil, err
		}
		tokens = append(tokens, token)
	}
	return tokens, rows.Err()
}

func FindUploadToken(ctx context.Context, db *sql.DB, uid string) (UploadToken, error) {
	var token UploadToken
	err := db.QueryRowContext(ctx, uploadTokenDetails+` WHERE t.uid = ?`, uid).
		Scan(&token.UID, &token.AppUID, &token.AppName, &token.CreatedAt, &token.LastUsedAt)
	return token, err
}

func RevokeUploadToken(ctx context.Context, db *sql.DB, uid string) error {
	_, err := db.ExecContext(ctx, `DELETE FROM upload_tokens WHERE uid = ?`, uid)
	return err
}

// AuthenticateUploadToken records the use of a valid token and returns its allowed app UID.
// An empty UID grants access to all apps. An unknown token returns sql.ErrNoRows.
func AuthenticateUploadToken(ctx context.Context, db *sql.DB, token string) (string, error) {
	hash := sha256.Sum256([]byte(token))
	var appUID string
	err := db.QueryRowContext(ctx, `
		UPDATE upload_tokens SET last_used_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE token_hash = ?
		RETURNING COALESCE(app_uid, '')`, hash[:]).Scan(&appUID)
	return appUID, err
}
