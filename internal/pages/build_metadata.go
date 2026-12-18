package pages

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"parcel/internal/store"
)

const maxReleaseNotesRunes = 4000

var (
	errBuildMetadata = errors.New("invalid build metadata")
	fullGitHash      = regexp.MustCompile(`^(?:[0-9a-fA-F]{40}|[0-9a-fA-F]{64})$`)
)

func normalizeReleaseNotes(notes string) (string, error) {
	notes = strings.ReplaceAll(notes, "\r\n", "\n")
	if !utf8.ValidString(notes) || utf8.RuneCountInString(notes) > maxReleaseNotesRunes || strings.ContainsRune(notes, 0) {
		return "", fmt.Errorf("release notes must be valid text of at most %d characters", maxReleaseNotesRunes)
	}
	return strings.TrimSpace(notes), nil
}

func parseBuildMetadata(fields map[string]string) (store.BuildMetadata, error) {
	notes, err := normalizeReleaseNotes(fields["release_notes"])
	if err != nil {
		return store.BuildMetadata{}, fmt.Errorf("%w: %w", errBuildMetadata, err)
	}
	metadata := store.BuildMetadata{ReleaseNotes: notes}
	commit, hasCommit := fields["git_commit"]
	dirty, hasDirty := fields["git_dirty"]
	if hasCommit || hasDirty {
		if !fullGitHash.MatchString(commit) || (dirty != "true" && dirty != "false") {
			return store.BuildMetadata{}, fmt.Errorf("%w: send a full git_commit hash and git_dirty as true or false together", errBuildMetadata)
		}
		metadata.GitCommit = strings.ToLower(commit)
		metadata.GitDirty = new(dirty == "true")
	}
	return metadata, nil
}

type buildMetadataJSON struct {
	ReleaseNotes string `json:"releaseNotes,omitempty"`
	GitCommit    string `json:"gitCommit,omitempty"`
	GitDirty     *bool  `json:"gitDirty,omitempty"`
}
