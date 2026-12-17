package pages

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"parcel/internal/store"
)

var (
	managedAppDir  = regexp.MustCompile(`^[23456789abcdefghjkmnpqrstuvwxyz]{12}$`)
	managedAPKName = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}\.apk$`)
)

type cleanupItem struct {
	Index      int
	Name, Path string
	Date       time.Time
	Upload     store.StoredUpload
	File       fs.FileInfo // Set only for an untracked file.
}

type cleanupResult struct {
	Marked, Removed int
	Skipped, Failed []cleanupIssue
}

type cleanupIssue struct {
	Item   cleanupItem
	Reason string
}

func openVerifiedDir(info fs.FileInfo, open func() (*os.Root, error)) (*os.Root, error) {
	root, err := open()
	if err != nil {
		return nil, err
	}
	opened, err := root.Stat(".")
	if err == nil && !os.SameFile(info, opened) {
		err = fmt.Errorf("storage directory changed while opening it")
	}
	if err != nil {
		root.Close()
		return nil, err
	}
	return root, nil
}

func openCleanupRoot() (*os.Root, fs.FileInfo, error) {
	info, err := os.Lstat(apkStorageRoot)
	if err != nil {
		return nil, nil, err
	}
	if !info.IsDir() {
		return nil, nil, fmt.Errorf("upload storage is not a real directory")
	}
	root, err := openVerifiedDir(info, func() (*os.Root, error) { return os.OpenRoot(apkStorageRoot) })
	return root, info, err
}

// Pin each real directory before proceeding. A symlink or unexpected file type
// is not evidence that an upload is missing and must never be followed for deletion.
func openAPKDir(root *os.Root, dir string) (*os.Root, error) {
	openChild := func(parent *os.Root, name string) (*os.Root, error) {
		info, err := parent.Lstat(name)
		if err != nil || !info.IsDir() {
			return nil, err
		}
		return openVerifiedDir(info, func() (*os.Root, error) { return parent.OpenRoot(name) })
	}
	app, err := openChild(root, filepath.Dir(dir))
	if err != nil || app == nil {
		return nil, err
	}
	defer app.Close()
	return openChild(app, filepath.Base(dir))
}

func cleanupAPKInfo(root *os.Root, path string) (fs.FileInfo, error) {
	info, err := root.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, err
	}
	return info, nil
}

func findCleanupAPK(root *os.Root, path string) (fs.FileInfo, error) {
	parent, err := openAPKDir(root, filepath.Dir(path))
	if err != nil || parent == nil {
		return nil, err
	}
	defer parent.Close()
	return cleanupAPKInfo(parent, filepath.Base(path))
}

func cleanupRelativePath(path string) (string, bool) {
	base, err := filepath.Abs(apkStorageRoot)
	if err != nil {
		return "", false
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
	relative, err := filepath.Rel(base, absolute)
	return relative, err == nil && filepath.IsLocal(relative)
}

func cleanupUploadPaths(uploads []store.StoredUpload) map[string]bool {
	paths := make(map[string]bool, len(uploads))
	for _, upload := range uploads {
		if path, ok := cleanupRelativePath(upload.Path); ok {
			paths[path] = true
		}
	}
	return paths
}

func scanLostFiles(ctx context.Context, db *sql.DB) (cleanupPlan, error) {
	apkStorageMu.Lock()
	defer apkStorageMu.Unlock()

	uploads, err := store.ListStoredUploads(ctx, db)
	if err != nil {
		return cleanupPlan{}, err
	}
	root, rootInfo, err := openCleanupRoot()
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) && len(uploads) == 0 {
			return cleanupPlan{}, nil // Storage is created on the first successful upload.
		}
		return cleanupPlan{}, err
	}
	defer root.Close()

	var items []cleanupItem
	for _, upload := range uploads {
		if err := ctx.Err(); err != nil {
			return cleanupPlan{}, err
		}
		if upload.Lost {
			continue
		}
		path, ok := cleanupRelativePath(upload.Path)
		parts := strings.Split(path, string(filepath.Separator))
		if !ok || len(parts) != 3 || !managedAppDir.MatchString(parts[0]) || parts[1] != "apk" ||
			!managedAPKName.MatchString(parts[2]) || parts[2] != upload.UID+".apk" {
			continue
		}
		_, err := findCleanupAPK(root, path)
		if !errors.Is(err, fs.ErrNotExist) {
			if err != nil {
				return cleanupPlan{}, err
			}
			continue
		}
		date, _ := time.Parse(time.RFC3339, upload.UploadedAt)
		items = append(items, cleanupItem{Name: upload.Filename, Path: path, Date: date, Upload: upload})
	}
	items, err = scanUntrackedAPKs(ctx, root, cleanupUploadPaths(uploads), items)
	if err != nil {
		return cleanupPlan{}, err
	}
	slices.SortFunc(items, func(a, b cleanupItem) int {
		return cmp.Or(b.Date.Compare(a.Date), cmp.Compare(a.Path, b.Path), cmp.Compare(a.Upload.UID, b.Upload.UID))
	})
	for i := range items {
		items[i].Index = i
	}
	return cleanupPlan{Items: items, RootInfo: rootInfo}, nil
}

func scanUntrackedAPKs(ctx context.Context, root *os.Root, paths map[string]bool, items []cleanupItem) ([]cleanupItem, error) {
	apps, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	for _, app := range apps {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !app.IsDir() || !managedAppDir.MatchString(app.Name()) {
			continue
		}
		dir := filepath.Join(app.Name(), "apk")
		apkDir, err := openAPKDir(root, dir)
		if errors.Is(err, fs.ErrNotExist) || (err == nil && apkDir == nil) {
			continue
		}
		if err != nil {
			return nil, err
		}
		items, err = scanUntrackedAPKDir(ctx, apkDir, dir, paths, items)
		apkDir.Close()
		if err != nil {
			return nil, err
		}
	}
	return items, nil
}

func scanUntrackedAPKDir(ctx context.Context, apkDir *os.Root, dir string, paths map[string]bool, items []cleanupItem) ([]cleanupItem, error) {
	files, err := fs.ReadDir(apkDir.FS(), ".")
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name := file.Name()
		path := filepath.Join(dir, name)
		// The exact Parcel APK layout is a reserved storage namespace, not a general file browser.
		if paths[path] || !managedAPKName.MatchString(name) {
			continue
		}
		info, err := cleanupAPKInfo(apkDir, name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if info == nil {
			continue
		}
		items = append(items, cleanupItem{Name: name, Path: path, Date: info.ModTime(), File: info})
	}
	return items, nil
}

func processLostFiles(ctx context.Context, db *sql.DB, plan cleanupPlan) (cleanupResult, error) {
	apkStorageMu.Lock()
	defer apkStorageMu.Unlock()

	var result cleanupResult
	uploads, err := store.ListStoredUploads(ctx, db)
	if err != nil {
		return result, err
	}
	paths := cleanupUploadPaths(uploads)
	root, info, err := openCleanupRoot()
	if err != nil {
		return result, err
	}
	defer root.Close()
	if !os.SameFile(plan.RootInfo, info) {
		return result, fmt.Errorf("upload storage changed after the scan")
	}

	for _, item := range plan.Items {
		if ctx.Err() != nil {
			result.Skipped = append(result.Skipped, cleanupIssue{item, "The request ended before this change could be applied."})
			continue
		}
		reason, err := processCleanupItem(ctx, db, root, paths, item)
		switch {
		case err != nil:
			log.Printf("cleanup %q: %v", item.Path, err)
			result.Failed = append(result.Failed, cleanupIssue{item, "Couldn’t apply the change."})
		case reason != "":
			result.Skipped = append(result.Skipped, cleanupIssue{item, reason})
		case item.File != nil:
			result.Removed++
		default:
			result.Marked++
		}
	}
	return result, nil
}

func processCleanupItem(ctx context.Context, db *sql.DB, root *os.Root, paths map[string]bool, item cleanupItem) (string, error) {
	if item.File == nil {
		_, err := findCleanupAPK(root, item.Path)
		if err == nil {
			return "The storage path is no longer missing.", nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		marked, err := store.MarkUploadLost(ctx, db, item.Upload)
		if err != nil {
			return "", err
		}
		if !marked {
			return "The upload record changed after the scan.", nil
		}
		return "", nil
	}
	if paths[item.Path] {
		return "The file now has a database record.", nil
	}
	parent, err := openAPKDir(root, filepath.Dir(item.Path))
	if errors.Is(err, fs.ErrNotExist) || (err == nil && parent == nil) {
		return "The file changed or is no longer present.", nil
	}
	if err != nil {
		return "", err
	}
	defer parent.Close()
	name := filepath.Base(item.Path)
	info, err := cleanupAPKInfo(parent, name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if info == nil || !os.SameFile(info, item.File) || info.Size() != item.File.Size() || !info.ModTime().Equal(item.File.ModTime()) {
		return "The file changed or is no longer present.", nil
	}
	err = parent.Remove(name)
	if errors.Is(err, fs.ErrNotExist) {
		return "The file is no longer present.", nil
	}
	return "", err
}
