package ids

import (
	"github.com/google/uuid"
	gonanoid "github.com/matoous/go-nanoid/v2"
)

// Match mind-proxy's alphabet so public IDs avoid ambiguous characters.
const alphabet = "23456789abcdefghjkmnpqrstuvwxyz"
const uidLength = 12

// NewUID generates an ID for an app, app platform, or build.
func NewUID() (string, error) {
	return gonanoid.Generate(alphabet, uidLength)
}

// NewUploadUID generates the UUID v4 used for an upload and its filename stem.
func NewUploadUID() (string, error) {
	id, err := uuid.NewRandom()
	if err != nil {
		return "", err
	}
	return id.String(), nil
}
