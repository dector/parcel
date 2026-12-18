package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
)

func uploadTokenPath(base *url.URL, uid string) (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find user config directory: %w", err)
	}
	// Bind credentials to the server URL, not to an alias that can be repointed.
	serverHash := sha256.Sum256([]byte(base.String()))
	return filepath.Join(dir, "parcel", "credentials", fmt.Sprintf("%x", serverHash), uid+".token"), nil
}

func saveUploadToken(path, token string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".token-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.WriteString(token)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
