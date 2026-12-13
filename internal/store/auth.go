package store

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"regexp"
	"unicode/utf8"

	"parcel/internal/ids"
)

var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,64}$`)

const maxPasswordBytes = 1024

func CreateUser(ctx context.Context, db *sql.DB, username, password string) error {
	if !usernamePattern.MatchString(username) {
		return errors.New("username must be 1–64 letters, digits, dots, underscores or hyphens")
	}
	if !utf8.ValidString(password) || utf8.RuneCountInString(password) < 3 || len(password) > maxPasswordBytes {
		return errors.New("password must be valid UTF-8, at least 3 characters and at most 1024 bytes")
	}
	var salt [16]byte
	rand.Read(salt[:])
	hash, err := derivePassword(password, salt[:])
	if err != nil {
		return err
	}
	result, err := db.ExecContext(ctx, `INSERT INTO users (username, password_salt, password_hash) VALUES (?, ?, ?)
		ON CONFLICT(username) DO NOTHING`, username, salt[:], hash)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return errors.New("username already exists")
	}
	return nil
}

func derivePassword(password string, salt []byte) ([]byte, error) {
	return pbkdf2.Key(sha256.New, password, salt, 600_000, 32)
}

func Authenticate(ctx context.Context, db *sql.DB, username, password string) (int64, error) {
	if !usernamePattern.MatchString(username) || len(password) == 0 || len(password) > maxPasswordBytes {
		return 0, sql.ErrNoRows
	}
	var id int64
	var salt, hash []byte
	err := db.QueryRowContext(ctx, `SELECT id, password_salt, password_hash FROM users WHERE username = ?`, username).Scan(&id, &salt, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		// Do the same work for an unknown username.
		salt, hash = make([]byte, 16), make([]byte, 32)
	} else if err != nil {
		return 0, err
	}
	candidate, deriveErr := derivePassword(password, salt)
	if deriveErr != nil {
		return 0, deriveErr
	}
	if subtle.ConstantTimeCompare(candidate, hash) != 1 || err != nil {
		return 0, sql.ErrNoRows
	}
	return id, nil
}

// Session contains display metadata, not the credential used to authenticate.
type Session struct {
	UID       string
	CreatedAt string
}

type SessionIdentity struct {
	UID      string
	UserID   int64
	Username string
}

func CreateSession(ctx context.Context, db *sql.DB, userID int64) (string, error) {
	uid, err := ids.NewUID()
	if err != nil {
		return "", err
	}
	var random [32]byte
	rand.Read(random[:])
	token := base64.RawURLEncoding.EncodeToString(random[:])
	hash := sha256.Sum256([]byte(token))
	_, err = db.ExecContext(ctx, `INSERT INTO sessions (uid, token_hash, user_id) VALUES (?, ?, ?)`, uid, hash[:], userID)
	if err != nil {
		return "", err
	}
	return token, nil
}

func FindSession(ctx context.Context, db *sql.DB, token string) (SessionIdentity, error) {
	var session SessionIdentity
	if len(token) != base64.RawURLEncoding.EncodedLen(32) {
		return session, sql.ErrNoRows
	}
	hash := sha256.Sum256([]byte(token))
	err := db.QueryRowContext(ctx, `SELECT sessions.uid, users.id, users.username
		FROM sessions JOIN users ON sessions.user_id = users.id WHERE sessions.token_hash = ?`, hash[:]).
		Scan(&session.UID, &session.UserID, &session.Username)
	return session, err
}

func ListSessions(ctx context.Context, db *sql.DB, userID int64) ([]Session, error) {
	rows, err := db.QueryContext(ctx, `SELECT uid, created_at FROM sessions WHERE user_id = ? ORDER BY created_at DESC, uid`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var sessions []Session
	for rows.Next() {
		var session Session
		if err := rows.Scan(&session.UID, &session.CreatedAt); err != nil {
			return nil, err
		}
		sessions = append(sessions, session)
	}
	return sessions, rows.Err()
}

func RevokeSession(ctx context.Context, db *sql.DB, userID int64, uid string) error {
	result, err := db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND uid = ?`, userID, uid)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}
