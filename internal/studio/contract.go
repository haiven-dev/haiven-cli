package studio

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
)

// Surface and Revision name the embedded upload description.
const (
	Surface  = "upload/v0"
	Revision = "0.1.0"
)

// videoMaxBytes repeats the API default of MEDIA_VIDEO_MAX_BYTES so a video
// over that size is refused before a request. The API remains the authority.
const videoMaxBytes = 375_000_000

//go:embed upload-v0.openapi.json
var openAPI []byte

// Description is the embedded upload description bytes.
func Description() []byte { return openAPI }

// Info is the contract identity reported on every studio result.
type Info struct {
	Surface  string `json:"surface"`
	Revision string `json:"revision"`
	Digest   string `json:"digest"`
}

// Contract is the identity of the embedded description.
func Contract() Info {
	sum := sha256.Sum256(openAPI)
	return Info{Surface: Surface, Revision: Revision, Digest: "sha256:" + hex.EncodeToString(sum[:])}
}

// VideoMaxBytes is the early video size cap, in bytes.
func VideoMaxBytes() int64 { return videoMaxBytes }
