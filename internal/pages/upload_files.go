package pages

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/detector/go-android-libs/apk"

	"parcel/internal/ids"
	"parcel/internal/store"
)

const (
	apkStorageRoot     = "data/uploads"
	maxAPKSize         = 150_000_000
	pendingAPKLifetime = 30 * time.Minute
)

// Keep cleanup from seeing or removing a file between its final rename and database commit.
var apkStorageMu sync.Mutex

var (
	errAPKTooLarge = errors.New("APK exceeds size limit")
	errUploadForm  = errors.New("invalid upload form")
	errInvalidAPK  = errors.New("invalid APK metadata")
)

type apkSummary struct {
	Filename               string
	SizeBytes              int64
	PackageID, VersionName string
	VersionCode            int64
	NewPackage             bool
}

type pendingAPK struct {
	summary         apkSummary
	path, sha256    string
	appUID, appName string
	expiresAt       time.Time
	timer           *time.Timer
}

type apkUploads struct {
	db      *sql.DB
	mu      sync.Mutex
	pending map[string]*pendingAPK
}

func (u *apkUploads) add(token string, staged *pendingAPK) {
	u.mu.Lock()
	defer u.mu.Unlock()
	staged.expiresAt = time.Now().Add(pendingAPKLifetime)
	u.pending[token] = staged
	staged.timer = time.AfterFunc(pendingAPKLifetime, func() {
		u.mu.Lock()
		current := u.pending[token]
		if current == staged {
			delete(u.pending, token)
		}
		u.mu.Unlock()
		if current == staged {
			removeUploadFile(staged.path)
		}
	})
}

// Taking a token gives exactly one request ownership of the staged file.
func (u *apkUploads) get(uid, token string, take bool) *pendingAPK {
	u.mu.Lock()
	defer u.mu.Unlock()
	staged := u.pending[token]
	if staged == nil || staged.appUID != uid || !time.Now().Before(staged.expiresAt) {
		return nil
	}
	if take {
		delete(u.pending, token)
		staged.timer.Stop()
	}
	return staged
}

func stageAPK(w http.ResponseWriter, r *http.Request) (*pendingAPK, error) {
	// Allow room for the multipart headers while enforcing the exact file limit below.
	r.Body = http.MaxBytesReader(w, r.Body, maxAPKSize+(64<<10))
	form, err := r.MultipartReader()
	if err != nil {
		return nil, errUploadForm
	}
	part, err := form.NextPart()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errUploadForm, err)
	}
	filename := part.FileName()
	if part.FormName() != "apk" || filename == "" {
		return nil, errUploadForm
	}

	file, err := os.CreateTemp("", "parcel-*.apk")
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		_ = file.Close()
		if !keep {
			removeUploadFile(file.Name())
		}
	}()

	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(file, hash), io.LimitReader(part, maxAPKSize+1))
	if err != nil {
		return nil, fmt.Errorf("copy upload: %w", err)
	}
	if size > maxAPKSize {
		return nil, errAPKTooLarge
	}
	if _, err := form.NextPart(); err != io.EOF {
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errUploadForm, err)
		}
		return nil, errUploadForm
	}
	if err := file.Close(); err != nil {
		return nil, err
	}

	manifest, err := apk.Inspect(file.Name())
	if err != nil || !androidPackageID.MatchString(manifest.PackageID) || manifest.VersionCode <= 0 {
		return nil, errInvalidAPK
	}
	keep = true
	return &pendingAPK{
		path: file.Name(), sha256: hex.EncodeToString(hash.Sum(nil)),
		summary: apkSummary{
			Filename: filename, SizeBytes: size, PackageID: manifest.PackageID,
			VersionCode: manifest.VersionCode, VersionName: manifest.VersionName,
		},
	}, nil
}

func saveAPK(ctx context.Context, db *sql.DB, staged *pendingAPK, label string, requireRegisteredPackage bool) (string, error) {
	uid, err := ids.NewUploadUID()
	if err != nil {
		return "", err
	}
	apkStorageMu.Lock()
	defer apkStorageMu.Unlock()

	dir := filepath.Join(apkStorageRoot, staged.appUID, "apk")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	path := filepath.Join(dir, uid+".apk")
	if err := persistAPK(staged.path, path); err != nil {
		return "", err
	}

	err = store.SaveAPK(ctx, db, store.APKUpload{
		UID: uid, AppUID: staged.appUID, PackageID: staged.summary.PackageID, PackageLabel: label,
		VersionCode: staged.summary.VersionCode, VersionName: staged.summary.VersionName,
		OriginalFilename: staged.summary.Filename, SizeBytes: staged.summary.SizeBytes,
		StoragePath: path, SHA256: staged.sha256, RequireRegisteredPackage: requireRegisteredPackage,
	})
	if err != nil {
		removeUploadFile(path)
		return "", err
	}
	return uid, nil
}

func persistAPK(stagedPath, destination string) error {
	// /tmp and data/ may be on different filesystems. Copy beside the destination,
	// then rename so the final path never contains a partial upload.
	source, err := os.Open(stagedPath)
	if err != nil {
		return err
	}
	defer source.Close()

	file, err := os.CreateTemp(filepath.Dir(destination), ".partial-*.apk")
	if err != nil {
		return err
	}
	defer func() {
		_ = file.Close()
		removeUploadFile(file.Name())
	}()
	if _, err := io.Copy(file, source); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), destination)
}

func removeUploadFile(path string) {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("remove APK file: %v", err)
	}
}
