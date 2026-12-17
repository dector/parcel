package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"strings"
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

// ListAppsWithUploadTokens lists projects with at least one project-scoped token.
func ListAppsWithUploadTokens(ctx context.Context, db *sql.DB) ([]AppIdentity, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT a.uid, a.name FROM apps a
		WHERE EXISTS (SELECT 1 FROM upload_tokens t WHERE t.app_uid = a.uid)
		ORDER BY a.name COLLATE NOCASE, a.uid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var apps []AppIdentity
	for rows.Next() {
		var app AppIdentity
		if err := rows.Scan(&app.UID, &app.Name); err != nil {
			return nil, err
		}
		apps = append(apps, app)
	}
	return apps, rows.Err()
}

type UploadTokenPage struct {
	Tokens        []UploadToken
	Number, Total int
}

// ListUploadTokenPage lists tokens scoped to appUIDs, or all tokens if appUIDs is empty.
func ListUploadTokenPage(ctx context.Context, db *sql.DB, appUIDs []string, page, pageSize int) (UploadTokenPage, error) {
	var where string
	args := make([]any, 0, len(appUIDs)+2)
	if len(appUIDs) > 0 {
		where = ` WHERE t.app_uid IN (?` + strings.Repeat(", ?", len(appUIDs)-1) + `)`
		for _, uid := range appUIDs {
			args = append(args, uid)
		}
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM upload_tokens t`+where, args...).Scan(&count); err != nil {
		return UploadTokenPage{}, err
	}
	result := UploadTokenPage{Total: max(1, (count+pageSize-1)/pageSize)}
	result.Number = min(max(1, page), result.Total)
	args = append(args, pageSize, (result.Number-1)*pageSize)
	rows, err := db.QueryContext(ctx, uploadTokenDetails+where+` ORDER BY t.rowid DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return UploadTokenPage{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var token UploadToken
		if err := rows.Scan(&token.UID, &token.AppUID, &token.AppName, &token.CreatedAt, &token.LastUsedAt); err != nil {
			return UploadTokenPage{}, err
		}
		result.Tokens = append(result.Tokens, token)
	}
	return result, rows.Err()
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
