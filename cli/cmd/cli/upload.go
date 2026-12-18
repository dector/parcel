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
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/urfave/cli/v3"
	"golang.org/x/term"
)

type uploadMetadata struct {
	notes, gitCommit string
	gitDirty         bool
}

func uploadAPK(ctx context.Context, cmd *cli.Command) error {
	initToken := cmd.Bool("init")
	if initToken {
		if cmd.Args().Len() != 0 || cmd.Bool("init-package-id") || cmd.IsSet("notes") || cmd.IsSet("include-git") {
			return errors.New("usage: parcel upload [--server NAME] --init")
		}
	} else if cmd.Args().Len() != 1 {
		return errors.New("usage: parcel upload [--server NAME] [--init-package-id] [--notes TEXT] [--include-git] APK")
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

	if initToken {
		return initUploadToken(ctx, cmd.Writer, server.name, base, uid)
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
	token, err := uploadToken(server.name, base, uid)
	if err != nil {
		return err
	}
	metadata := uploadMetadata{notes: cmd.String("notes")}
	if cmd.Bool("include-git") {
		metadata.gitCommit, metadata.gitDirty, err = gitBuildMetadata(ctx)
		if err != nil {
			return err
		}
	}
	link, err := postAPK(ctx, base, uid, token, file, info, cmd.Bool("init-package-id"), metadata)
	if err != nil {
		return fmt.Errorf("upload APK: %w", err)
	}
	fmt.Fprintln(cmd.Writer, link)
	return nil
}

func gitBuildMetadata(ctx context.Context) (string, bool, error) {
	commit, err := exec.CommandContext(ctx, "git", "rev-parse", "--verify", "HEAD^{commit}").Output()
	if err != nil {
		return "", false, fmt.Errorf("--include-git requires a Git checkout with a commit: %w", err)
	}
	status, err := exec.CommandContext(ctx, "git", "--no-optional-locks", "status", "--porcelain=v1", "--untracked-files=normal", "--ignore-submodules=none").Output()
	if err != nil {
		return "", false, fmt.Errorf("read Git working tree status: %w", err)
	}
	return strings.TrimSpace(string(commit)), len(status) != 0, nil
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

func uploadToken(server string, base *url.URL, uid string) (string, error) {
	if token := strings.TrimSpace(os.Getenv("PARCEL_UPLOAD_TOKEN")); token != "" {
		return token, nil
	}
	path, err := uploadTokenPath(base, uid)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err == nil {
		defer clear(data)
		token := bytes.TrimSpace(data)
		if len(token) == 0 {
			return "", errors.New("saved upload token is empty; run parcel upload --init to replace it")
		}
		return string(token), nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("read saved upload token: %w", err)
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return "", errors.New("no saved upload token; set PARCEL_UPLOAD_TOKEN or run parcel upload --init from a terminal")
	}
	return promptUploadToken(server, base, uid)
}

func promptUploadToken(server string, base *url.URL, uid string) (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return "", errors.New("an upload token prompt requires a terminal")
	}
	fmt.Fprintf(os.Stderr, "Upload token for app %q on %q (%s): ", uid, server, base)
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

func postAPK(ctx context.Context, base *url.URL, uid, token string, file *os.File, info os.FileInfo, initPackageID bool, metadata uploadMetadata) (string, error) {
	// Buffer only the multipart framing, so the APK can stream with a known length.
	var frame bytes.Buffer
	form := multipart.NewWriter(&frame)
	if metadata.notes != "" {
		if err := form.WriteField("release_notes", metadata.notes); err != nil {
			return "", err
		}
	}
	if metadata.gitCommit != "" {
		if err := form.WriteField("git_commit", metadata.gitCommit); err != nil {
			return "", err
		}
		if err := form.WriteField("git_dirty", strconv.FormatBool(metadata.gitDirty)); err != nil {
			return "", err
		}
	}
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
