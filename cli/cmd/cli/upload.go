package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/urfave/cli/v3"
	"golang.org/x/term"
)

func uploadAPK(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 1 {
		return errors.New("usage: parcel upload [--server NAME] [--init-package-id] APK")
	}
	uid, linkedServer, err := readRepoConfig(ctx)
	if err != nil {
		return err
	}
	_, _, servers, err := readManifest()
	if err != nil {
		return err
	}
	server, err := selectUploadServer(servers, linkedServer, cmd.String("server"))
	if err != nil {
		return err
	}
	base, err := serverURL(server.url)
	if err != nil {
		return fmt.Errorf("server %q: %w", server.name, err)
	}

	file, err := os.Open(cmd.Args().First())
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("APK must be a regular file")
	}
	token, err := uploadToken(server.name, base)
	if err != nil {
		return err
	}
	link, err := postAPK(ctx, base, uid, token, file, info, cmd.Bool("init-package-id"))
	if err != nil {
		return fmt.Errorf("upload APK: %w", err)
	}
	fmt.Fprintln(cmd.Writer, link)
	return nil
}

func selectUploadServer(servers []serverConfig, linked, requested string) (serverConfig, error) {
	if len(servers) == 0 {
		return serverConfig{}, errors.New("no servers configured; run parcel +init first")
	}
	if linked != "" && requested != "" && linked != requested {
		return serverConfig{}, fmt.Errorf("this app is linked to server %q; --server cannot change it", linked)
	}
	name := linked
	if name == "" {
		name = requested
	}
	if name == "" {
		if len(servers) == 1 {
			return servers[0], nil
		}
		return serverConfig{}, errors.New("this link does not specify a server; pass --server NAME")
	}
	for _, server := range servers {
		if server.name == name {
			return server, nil
		}
	}
	return serverConfig{}, fmt.Errorf("server %q is not configured; run parcel +init to add it", name)
}

func uploadToken(server string, base *url.URL) (string, error) {
	if token := strings.TrimSpace(os.Getenv("PARCEL_UPLOAD_TOKEN")); token != "" {
		return token, nil
	}
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return "", errors.New("set PARCEL_UPLOAD_TOKEN to upload without a terminal")
	}
	fmt.Fprintf(os.Stderr, "Upload token for %q (%s): ", server, base)
	secret, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	defer clear(secret)
	if err != nil {
		return "", err
	}
	token := bytes.TrimSpace(secret)
	if len(token) == 0 {
		return "", errors.New("upload token is required")
	}
	return string(token), nil
}

func postAPK(ctx context.Context, base *url.URL, uid, token string, file *os.File, info os.FileInfo, initPackageID bool) (string, error) {
	// Buffer only the multipart framing, so the APK can stream with a known length.
	var frame bytes.Buffer
	form := multipart.NewWriter(&frame)
	filename := filepath.Base(file.Name())
	if strings.ContainsAny(filename, "\r\n") {
		return "", errors.New("APK filename must not contain line breaks")
	}
	if _, err := form.CreateFormFile("apk", filename); err != nil {
		return "", err
	}
	prefixLen := frame.Len()
	if err := form.Close(); err != nil {
		return "", err
	}
	prefix, suffix := frame.Bytes()[:prefixLen], frame.Bytes()[prefixLen:]
	body := io.MultiReader(bytes.NewReader(prefix), io.LimitReader(file, info.Size()), bytes.NewReader(suffix))
	endpoint := base.JoinPath("api/v1/apps", uid, "uploads")
	if initPackageID {
		endpoint.RawQuery = "init_package_id=true"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), body)
	if err != nil {
		return "", err
	}
	req.ContentLength = int64(frame.Len()) + info.Size()
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	client := *apiClient
	client.Timeout = 10 * time.Minute
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	const maxResponse = 1 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxResponse {
		return "", errors.New("server response is too large")
	}
	var result struct {
		URL     string `json:"url"`
		Message string `json:"message"`
	}
	decodeErr := json.Unmarshal(data, &result)
	if resp.StatusCode != http.StatusCreated {
		if decodeErr == nil && result.Message != "" {
			return "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, result.Message)
		}
		return "", fmt.Errorf("server returned HTTP %d", resp.StatusCode)
	}
	if decodeErr != nil {
		return "", fmt.Errorf("upload succeeded but the server returned invalid JSON: %w", decodeErr)
	}
	if result.URL == "" {
		return "", errors.New("upload succeeded but the server did not return a link")
	}
	link, err := base.Parse(result.URL)
	if err != nil {
		return "", fmt.Errorf("upload succeeded but the server returned an invalid link: %w", err)
	}
	return link.String(), nil
}
