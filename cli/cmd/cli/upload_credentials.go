package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
)

func initUploadToken(ctx context.Context, out io.Writer, server string, base *url.URL, uid string) error {
	token, err := promptUploadToken(server, base, uid)
	if err != nil {
		return err
	}
	type appIdentity struct {
		UID string `json:"uid"`
	}
	var apps []appIdentity
	if err := fetchJSON(ctx, base, "api/v1/apps", token, &apps); err != nil {
		return fmt.Errorf("verify upload token: %w", err)
	}
	if !slices.ContainsFunc(apps, func(app appIdentity) bool { return app.UID == uid }) {
		return fmt.Errorf("upload token does not allow access to app %q", uid)
	}

	path, err := uploadTokenPath(base, uid)
	if err != nil {
		return err
	}
	if err := saveUploadToken(path, token); err != nil {
		return fmt.Errorf("save upload token: %w", err)
	}
	fmt.Fprintf(out, "Saved upload token for app %q on %q.\n", uid, server)
	return nil
}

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
