// Package apk reads package metadata from Android APKs.
package apk

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	manifestPath    = "AndroidManifest.xml"
	maxManifestSize = 4 << 20 // Uncompressed bytes.
)

// Manifest contains the package metadata declared by the APK.
type Manifest struct {
	PackageID   string
	VersionCode int64
	VersionName string // Empty if absent or stored as a resource reference.
}

// Inspect reads the binary AndroidManifest.xml at the root of an APK.
// It does not verify signatures or check whether the APK is installable.
func Inspect(path string) (Manifest, error) {
	data, err := readManifest(path)
	if err != nil {
		return Manifest{}, err
	}
	m, err := parseManifest(data)
	if err != nil {
		return Manifest{}, fmt.Errorf("%s: %w", manifestPath, err)
	}
	return m, nil
}

func readManifest(path string) ([]byte, error) {
	z, err := zip.OpenReader(path)
	if z != nil {
		defer z.Close()
	}
	if err != nil {
		return nil, fmt.Errorf("open APK: %w", err)
	}

	var entry *zip.File
	for _, f := range z.File {
		if f.Name != manifestPath {
			continue
		}
		if entry != nil {
			return nil, errors.New("APK has duplicate root AndroidManifest.xml entries")
		}
		entry = f
	}
	if entry == nil || !entry.Mode().IsRegular() {
		return nil, errors.New("APK has no regular root AndroidManifest.xml entry")
	}
	if entry.UncompressedSize64 > maxManifestSize {
		return nil, errors.New("AndroidManifest.xml exceeds the 4 MiB limit")
	}
	r, err := entry.Open()
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", manifestPath, err)
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, maxManifestSize+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", manifestPath, err)
	}
	if len(data) > maxManifestSize {
		return nil, errors.New("AndroidManifest.xml exceeds the 4 MiB limit")
	}
	return data, nil
}

func validPackageID(id string) bool {
	if id == "android" {
		return true
	}
	if !strings.Contains(id, ".") {
		return false
	}
	for part := range strings.SplitSeq(id, ".") {
		if part == "" {
			return false
		}
		for i := 0; i < len(part); i++ {
			c := part[i]
			letter := 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
			if !letter && (i == 0 || !(c == '_' || '0' <= c && c <= '9')) {
				return false
			}
		}
	}
	return true
}
