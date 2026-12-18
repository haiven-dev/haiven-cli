package studio

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// Kind names accepted by `haiven studio media upload`.
const (
	KindBanner     = "banner"
	KindSquare     = "square"
	KindLandscape  = "landscape"
	KindPortrait   = "portrait"
	KindScreenshot = "screenshot"
	KindVideo      = "video"
)

// StoreKinds are the single-image slots. Banner is sent as heroImage.
func StoreKinds() map[string]string {
	return map[string]string{
		KindBanner:    "heroImage",
		KindSquare:    "square",
		KindLandscape: "landscape",
		KindPortrait:  "portrait",
	}
}

// File is one local image or video after the type check.
type File struct {
	Path        string
	Rel         string
	Data        []byte
	ContentType string
	FileExt     string
	SHA256      string
}

// ReadFile stats, sniffs and loads one media file. A video over VideoMaxBytes
// is refused before the file is read. kind is a store kind, screenshot, video,
// or "image" for a thumbnail.
func ReadFile(cwd, path, kind string) (*File, error) {
	if path == "" {
		return nil, fmt.Errorf("a file path is required")
	}
	abs := path
	if !filepath.IsAbs(path) {
		abs = filepath.Join(cwd, path)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, fmt.Errorf("%s is a directory", path)
	}
	if kind == KindVideo && info.Size() > VideoMaxBytes() {
		return nil, fmt.Errorf("%s is %d bytes; video is limited to %d bytes", path, info.Size(), VideoMaxBytes())
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, err
	}
	if kind == KindVideo && int64(len(data)) > VideoMaxBytes() {
		return nil, fmt.Errorf("%s is %d bytes; video is limited to %d bytes", path, len(data), VideoMaxBytes())
	}
	contentType, fileExt, err := Sniff(path, data, kind == KindVideo)
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(cwd, abs)
	if err != nil {
		rel = path
	}
	sum := sha256.Sum256(data)
	return &File{
		Path:        abs,
		Rel:         filepath.ToSlash(rel),
		Data:        data,
		ContentType: contentType,
		FileExt:     fileExt,
		SHA256:      hex.EncodeToString(sum[:]),
	}, nil
}

// Sniff checks the extension and http.DetectContentType on the first 512 bytes.
// video selects MP4; otherwise the file must be JPEG, PNG or WebP.
func Sniff(path string, data []byte, video bool) (contentType, fileExt string, err error) {
	fileExt = strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
	want := ""
	switch fileExt {
	case "jpg", "jpeg":
		want = "image/jpeg"
	case "png":
		want = "image/png"
	case "webp":
		want = "image/webp"
	case "mp4":
		want = "video/mp4"
	default:
		if video {
			return "", "", fmt.Errorf("%s is not an MP4 video", path)
		}
		return "", "", fmt.Errorf("%s is not a JPEG, PNG or WebP image", path)
	}
	if video && want != "video/mp4" {
		return "", "", fmt.Errorf("%s is not an MP4 video", path)
	}
	if !video && want == "video/mp4" {
		return "", "", fmt.Errorf("%s is not a JPEG, PNG or WebP image", path)
	}
	sample := data
	if len(sample) > 512 {
		sample = sample[:512]
	}
	got := http.DetectContentType(sample)
	if got != want {
		return "", "", fmt.Errorf("%s content is %s, not %s", path, got, want)
	}
	return want, fileExt, nil
}
