package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/haiven-dev/haiven-cli/internal/result"
	"github.com/haiven-dev/haiven-cli/internal/studio"
)

const (
	statusUploaded = "uploaded"
	statusScanning = "scanning"
	statusRejected = "rejected"
	statusSkipped  = "skipped"
	statusFailed   = "failed"
	statusPlanned  = "planned"
)

func runStudioMediaList(c *call) {
	fs := c.flags()
	gameFlag := fs.String("game", "", "app UUID")
	baseFlag := fs.String("base-url", "", "API base URL")
	if _, ok := c.parse(fs, 0, 0); !ok {
		return
	}
	if *gameFlag != "" && !uuidOK(*gameFlag) {
		c.out.Fail(result.DiagInvalidFlag, "game must be a UUID")
		return
	}
	s, ok := c.openStudio(*baseFlag)
	if !ok || !s.connect(permEditApp, *gameFlag, gameRequired) {
		return
	}
	var body json.RawMessage
	if !s.get(s.appPath("/media"), nil, &body) {
		return
	}
	if len(body) == 0 {
		body = json.RawMessage("{}")
	}
	c.out.Data = studioMediaListData{GameID: s.gameID, Media: body, Contract: studio.Contract()}
	c.human = func(w io.Writer) {
		fmt.Fprintf(w, "game: %s\n", s.gameID)
	}
}

func runStudioMediaRemove(c *call) {
	fs := c.flags()
	gameFlag := fs.String("game", "", "app UUID")
	baseFlag := fs.String("base-url", "", "API base URL")
	preview := fs.Bool("preview", false, "plan the request without sending it")
	yes := fs.Bool("yes", false, "send the request")
	ids, ok := c.parse(fs, 1, -1)
	if !ok {
		return
	}
	for _, id := range ids {
		if !uuidOK(id) {
			c.out.Fail(result.DiagInvalidFlag, "media-id must be a UUID")
			return
		}
	}
	s, ok := c.openStudio(*baseFlag)
	if !ok || !s.confirm(*preview, *yes) || !s.connect(permEditApp, *gameFlag, gameRequired) {
		return
	}
	var listed json.RawMessage
	if !s.get(s.appPath("/media"), nil, &listed) {
		return
	}
	body := append([]string{}, ids...)
	if _, ok := s.send(http.MethodDelete, s.appPath("/media"), body, nil); !ok {
		return
	}
	s.finish(studioMediaRemoveData{studioWrite: s.writeHeader(s.applied())})
}

func runStudioMediaUpload(c *call) {
	fs := c.flags()
	kind := fs.String("kind", "", "banner, square, landscape, portrait, screenshot or video")
	thumbnail := fs.String("thumbnail", "", "thumbnail image for a video")
	title := fs.String("title", "", "video title")
	order := fs.Int64("display-order", -1, "first display order for screenshots or video")
	source := fs.String("source", "", "provenance source")
	sourceRef := fs.String("source-ref", "", "provenance source reference")
	consent := fs.String("consent-record", "", "provenance consent record")
	provFile := fs.String("provenance-file", "provenance.jsonl", "JSON Lines provenance file")
	gameFlag := fs.String("game", "", "app UUID")
	baseFlag := fs.String("base-url", "", "API base URL")
	preview := fs.Bool("preview", false, "plan the requests without sending them")
	yes := fs.Bool("yes", false, "send the requests")
	paths, ok := c.parse(fs, 1, -1)
	if !ok {
		return
	}
	if *gameFlag != "" && !uuidOK(*gameFlag) {
		c.out.Fail(result.DiagInvalidFlag, "game must be a UUID")
		return
	}
	if !knownKind(*kind) {
		c.out.Fail(result.DiagInvalidFlag, "kind must be banner, square, landscape, portrait, screenshot or video")
		return
	}
	if *kind == studio.KindVideo {
		if len(paths) != 1 {
			c.out.Fail(result.DiagInvalidFlag, "video takes one file")
			return
		}
		if *thumbnail == "" {
			c.out.Fail(result.DiagInvalidFlag, "video requires --thumbnail")
			return
		}
	} else if *thumbnail != "" {
		c.out.Fail(result.DiagInvalidFlag, "--thumbnail is only for video")
		return
	} else if _, store := studio.StoreKinds()[*kind]; store && len(paths) != 1 {
		c.out.Fail(result.DiagInvalidFlag, "%s takes one file", *kind)
		return
	}
	var orderSet bool
	fs.Visit(func(f *flag.Flag) { orderSet = orderSet || f.Name == "display-order" })
	if orderSet && (*kind != studio.KindScreenshot && *kind != studio.KindVideo ||
		*order < 0 || *order > math.MaxInt32-int64(len(paths)-1)) {
		c.out.Fail(result.DiagInvalidFlag, "display-order must fit the screenshot or video order range")
		return
	}
	files, err := readMedia(c.e.Cwd, paths, *kind)
	if err != nil {
		c.out.Data = studioErrorData{Contract: studio.Contract()}
		c.out.Fail(result.DiagStudioMediaFileInvalid, "%s", err.Error())
		return
	}
	var thumb *studio.File
	if *kind == studio.KindVideo {
		thumb, err = studio.ReadFile(c.e.Cwd, *thumbnail, "image")
		if err != nil {
			c.out.Data = studioErrorData{Contract: studio.Contract()}
			c.out.Fail(result.DiagStudioMediaFileInvalid, "%s", err.Error())
			return
		}
	}
	s, ok := c.openStudio(*baseFlag)
	if !ok || !s.confirm(*preview, *yes) || !s.connect(permEditApp, *gameFlag, gameRequired) {
		return
	}
	provPath := c.absPath(*provFile)
	known, err := studio.LoadProvenance(provPath)
	if err != nil {
		s.assignError()
		s.c.out.Fail(result.DiagStudioMediaFileInvalid, "%s", err.Error())
		return
	}
	var listed listedMedia
	if !s.get(s.appPath("/media"), nil, &listed) {
		return
	}
	plans := planUploads(*kind, files, known, listed, s.gameID, *order)
	for _, plan := range plans {
		if plan.ord > math.MaxInt32 {
			s.assignError()
			c.out.Fail(result.DiagInvalidFlag, "display order exceeds the API limit; pass --display-order")
			return
		}
	}
	videoTitle := *title
	if videoTitle == "" && len(files) == 1 {
		videoTitle = filepath.Base(files[0].Rel)
	}
	outcome := make([]fileOutcome, len(plans))
	for i := range plans {
		outcome[i] = fileOutcome{plan: plans[i], status: statusPlanned}
		if plans[i].mode == "skip" {
			outcome[i].status = statusSkipped
		}
	}
	var prov []studio.Provenance
	persist := func(item fileOutcome) bool {
		if !s.apply || item.plan.id == "" || item.status == statusPlanned {
			return true
		}
		row := studio.NewProvenance(s.gameID, *kind, item.plan.id, item.status, item.plan.file.Rel, item.plan.file.SHA256, *source, *sourceRef, *consent, s.self.ID)
		if err := row.Append(provPath); err != nil {
			s.assignError()
			c.out.Fail(result.DiagStudioMediaFileInvalid, "writing provenance: %v", err)
			return false
		}
		prov = append(prov, row)
		return true
	}
	body := mediaBody(*kind, videoTitle, plans, thumb)
	if body != nil {
		resp, sent := s.send(http.MethodPost, s.appPath("/media"), body, nil)
		if !sent {
			return
		}
		if s.apply {
			var created mediaCreated
			if err := decodeBody(resp, &created); err != nil {
				s.assignError()
				s.c.out.Fail(result.DiagInternalError, "reading POST %s: %v", s.appPath("/media"), err)
				return
			}
			if !s.applyCreated(*kind, outcome, created, thumb, persist) {
				return
			}
		}
	}
	for i := range outcome {
		item := &outcome[i]
		if item.plan.mode != "scan" {
			continue
		}
		completed := s.finishFile(item, completeBody{MediaIDs: []string{item.plan.id}})
		if !persist(*item) || !completed {
			return
		}
	}
	var problems []string
	filesOut := make([]studioMediaFile, len(outcome))
	for i, item := range outcome {
		filesOut[i] = studioMediaFile{
			File: item.plan.file.Rel, MediaID: item.plan.id, Status: item.status, SHA256: item.plan.file.SHA256,
		}
		if item.status == statusFailed || item.status == statusRejected {
			problems = append(problems, item.problem)
		}
	}
	data := studioMediaUploadData{studioWrite: s.writeHeader(s.applied()), Files: filesOut}
	if len(prov) > 0 {
		data.Provenance = prov
	}
	s.finish(data)
	if len(problems) > 0 && s.c.out.OK {
		s.c.out.Fail(result.DiagAPIHTTPError, "%s", strings.Join(problems, "; "))
	}
}

func knownKind(kind string) bool {
	if kind == studio.KindScreenshot || kind == studio.KindVideo {
		return true
	}
	_, ok := studio.StoreKinds()[kind]
	return ok
}

func readMedia(cwd string, paths []string, kind string) ([]*studio.File, error) {
	out := make([]*studio.File, 0, len(paths))
	for _, path := range paths {
		file, err := studio.ReadFile(cwd, path, kind)
		if err != nil {
			return nil, err
		}
		out = append(out, file)
	}
	return out, nil
}

type listedMedia struct {
	HeroImage   *listedArt    `json:"heroImage"`
	Square      *listedArt    `json:"square"`
	Landscape   *listedArt    `json:"landscape"`
	Portrait    *listedArt    `json:"portrait"`
	Screenshots []listedShot  `json:"screenshots"`
	Videos      []listedVideo `json:"videos"`
}

type listedArt struct {
	ID string `json:"id"`
}

type listedShot struct {
	ID           string `json:"id"`
	DisplayOrder int    `json:"displayOrder"`
}

type listedVideo struct {
	ID           string `json:"id"`
	DisplayOrder int    `json:"displayOrder"`
}

type uploadPlan struct {
	file *studio.File
	id   string
	ord  int64
	mode string
}

type fileOutcome struct {
	plan    uploadPlan
	status  string
	problem string
}

func planUploads(kind string, files []*studio.File, known []studio.Provenance, listed listedMedia, gameID string, next int64) []uploadPlan {
	ids := listed.ids()
	if next < 0 {
		next = int64(listed.maxOrder(kind)) + 1
	}
	plans := make([]uploadPlan, 0, len(files))
	for _, file := range files {
		if row, ok := studio.Latest(known, gameID, kind, file.SHA256); ok {
			if row.Status == statusScanning {
				plans = append(plans, uploadPlan{file: file, id: row.MediaID, mode: "scan"})
				continue
			}
			if ids[strings.ToLower(row.MediaID)] {
				plans = append(plans, uploadPlan{file: file, id: row.MediaID, mode: "skip"})
				continue
			}
		}
		plan := uploadPlan{file: file, mode: "send"}
		if kind == studio.KindScreenshot || kind == studio.KindVideo {
			plan.ord = next
			next++
		}
		plans = append(plans, plan)
	}
	return plans
}

func (m listedMedia) ids() map[string]bool {
	out := map[string]bool{}
	add := func(id string) {
		if id != "" {
			out[strings.ToLower(id)] = true
		}
	}
	if m.HeroImage != nil {
		add(m.HeroImage.ID)
	}
	if m.Square != nil {
		add(m.Square.ID)
	}
	if m.Landscape != nil {
		add(m.Landscape.ID)
	}
	if m.Portrait != nil {
		add(m.Portrait.ID)
	}
	for _, row := range m.Screenshots {
		add(row.ID)
	}
	for _, row := range m.Videos {
		add(row.ID)
	}
	return out
}

func (m listedMedia) maxOrder(kind string) int {
	max := -1
	if kind == studio.KindScreenshot {
		for _, row := range m.Screenshots {
			if row.DisplayOrder > max {
				max = row.DisplayOrder
			}
		}
	}
	if kind == studio.KindVideo {
		for _, row := range m.Videos {
			if row.DisplayOrder > max {
				max = row.DisplayOrder
			}
		}
	}
	return max
}

type storeArtBody struct {
	FileExt     string `json:"fileExt"`
	ContentType string `json:"contentType"`
}

type shotBody struct {
	FileExt      string `json:"fileExt"`
	ContentType  string `json:"contentType"`
	DisplayOrder int64  `json:"displayOrder"`
}

type videoBody struct {
	VideoTitle           string `json:"videoTitle"`
	FileExt              string `json:"fileExt"`
	ContentType          string `json:"contentType"`
	DisplayOrder         int64  `json:"displayOrder"`
	ThumbnailFileExt     string `json:"thumbnailFileExt"`
	ThumbnailContentType string `json:"thumbnailContentType"`
	FileSize             int64  `json:"fileSize"`
}

type mediaPost struct {
	HeroImage   *storeArtBody `json:"heroImage,omitempty"`
	Square      *storeArtBody `json:"square,omitempty"`
	Landscape   *storeArtBody `json:"landscape,omitempty"`
	Portrait    *storeArtBody `json:"portrait,omitempty"`
	Screenshots []shotBody    `json:"screenshots,omitempty"`
	Videos      []videoBody   `json:"videos,omitempty"`
}

func mediaBody(kind, title string, plans []uploadPlan, thumb *studio.File) *mediaPost {
	var shots []shotBody
	var videos []videoBody
	var art *storeArtBody
	for _, plan := range plans {
		if plan.mode != "send" {
			continue
		}
		switch kind {
		case studio.KindScreenshot:
			shots = append(shots, shotBody{
				FileExt: plan.file.FileExt, ContentType: plan.file.ContentType, DisplayOrder: plan.ord,
			})
		case studio.KindVideo:
			videos = append(videos, videoBody{
				VideoTitle: title, FileExt: plan.file.FileExt, ContentType: plan.file.ContentType,
				DisplayOrder: plan.ord, ThumbnailFileExt: thumb.FileExt, ThumbnailContentType: thumb.ContentType,
				FileSize: int64(len(plan.file.Data)),
			})
		default:
			art = &storeArtBody{FileExt: plan.file.FileExt, ContentType: plan.file.ContentType}
		}
	}
	if art == nil && len(shots) == 0 && len(videos) == 0 {
		return nil
	}
	body := &mediaPost{Screenshots: shots, Videos: videos}
	if art != nil {
		switch studio.StoreKinds()[kind] {
		case "heroImage":
			body.HeroImage = art
		case "square":
			body.Square = art
		case "landscape":
			body.Landscape = art
		case "portrait":
			body.Portrait = art
		}
	}
	return body
}

type presigned struct {
	ID                 string `json:"id"`
	PresignedURL       string `json:"presignedUrl"`
	ContentType        string `json:"contentType"`
	ContentDisposition string `json:"contentDisposition"`
	DisplayOrder       int64  `json:"displayOrder"`
}

type videoPresigned struct {
	presigned
	UploadID                    string   `json:"uploadId"`
	PartSize                    int64    `json:"partSize"`
	PartURLs                    []string `json:"partUrls"`
	ThumbnailID                 string   `json:"thumbnailID"`
	ThumbnailPresignedURL       string   `json:"thumbnailPresignedUrl"`
	ThumbnailContentType        string   `json:"thumbnailContentType"`
	ThumbnailContentDisposition string   `json:"thumbnailContentDisposition"`
}

type mediaCreated struct {
	Media struct {
		HeroImage   *presigned       `json:"heroImage"`
		Square      *presigned       `json:"square"`
		Landscape   *presigned       `json:"landscape"`
		Portrait    *presigned       `json:"portrait"`
		Screenshots []presigned      `json:"screenshots"`
		Videos      []videoPresigned `json:"videos"`
	} `json:"media"`
}

func (m mediaCreated) art(kind string) *presigned {
	switch studio.StoreKinds()[kind] {
	case "heroImage":
		return m.Media.HeroImage
	case "square":
		return m.Media.Square
	case "landscape":
		return m.Media.Landscape
	case "portrait":
		return m.Media.Portrait
	default:
		return nil
	}
}

type partsBody struct {
	MediaID     string `json:"mediaId"`
	UploadID    string `json:"uploadId"`
	PartNumbers []int  `json:"partNumbers"`
}

type completePart struct {
	PartNumber int    `json:"partNumber"`
	ETag       string `json:"etag"`
}

type completeUpload struct {
	MediaID  string         `json:"mediaId"`
	UploadID string         `json:"uploadId"`
	Parts    []completePart `json:"parts"`
}

type completeBody struct {
	MediaIDs        []string         `json:"mediaIds,omitempty"`
	VideoThumbnails []string         `json:"videoThumbnails,omitempty"`
	Uploads         []completeUpload `json:"uploads,omitempty"`
}

func (s *studioRun) applyCreated(kind string, outcome []fileOutcome, created mediaCreated, thumb *studio.File, persist func(fileOutcome) bool) bool {
	for i := range outcome {
		if outcome[i].plan.mode != "send" {
			continue
		}
		uploaded := s.uploadOne(kind, &outcome[i], created, thumb)
		if !persist(outcome[i]) || !uploaded {
			return false
		}
	}
	return true
}

func (s *studioRun) uploadOne(kind string, item *fileOutcome, created mediaCreated, thumb *studio.File) bool {
	if kind == studio.KindVideo {
		return s.uploadVideo(item, created, thumb)
	}
	upload := created.art(kind)
	if kind == studio.KindScreenshot {
		for i := range created.Media.Screenshots {
			shot := &created.Media.Screenshots[i]
			if shot.DisplayOrder == item.plan.ord {
				upload = shot
				break
			}
		}
	}
	if upload == nil || !uuidOK(upload.ID) || upload.PresignedURL == "" {
		item.status = statusFailed
		item.problem = item.plan.file.Rel + ": no upload URL"
		return true
	}
	item.plan.id = upload.ID
	code, err := s.putSingle(item.plan.file, *upload)
	if err != nil {
		return false
	}
	if code < 200 || code >= 300 {
		item.status = statusFailed
		item.problem = fmt.Sprintf("%s: PUT returned %d", item.plan.file.Rel, code)
		return true
	}
	return s.finishFile(item, completeBody{MediaIDs: []string{item.plan.id}})
}

func (s *studioRun) uploadVideo(item *fileOutcome, created mediaCreated, thumb *studio.File) bool {
	if len(created.Media.Videos) == 0 {
		item.status = statusFailed
		item.problem = item.plan.file.Rel + ": no upload URL"
		return true
	}
	video := created.Media.Videos[0]
	if !uuidOK(video.ID) || !uuidOK(video.ThumbnailID) || video.ThumbnailPresignedURL == "" {
		item.status = statusFailed
		item.problem = thumb.Rel + ": no thumbnail URL"
		return true
	}
	item.plan.id = video.ID
	code, err := s.putSingle(thumb, presigned{
		PresignedURL: video.ThumbnailPresignedURL, ContentType: video.ThumbnailContentType,
		ContentDisposition: video.ThumbnailContentDisposition,
	})
	if err != nil {
		return false
	}
	if code < 200 || code >= 300 {
		item.status = statusFailed
		item.problem = fmt.Sprintf("%s: PUT returned %d", thumb.Rel, code)
		return true
	}
	body := completeBody{MediaIDs: []string{item.plan.id}, VideoThumbnails: []string{video.ThumbnailID}}
	if video.UploadID != "" {
		n := partCount(int64(len(item.plan.file.Data)), video.PartSize)
		if n < 1 || len(video.PartURLs) != n {
			item.status = statusFailed
			item.problem = item.plan.file.Rel + ": part URLs do not match the file size"
			return true
		}
		parts, failed, stopped := s.putParts(item.plan.file.Rel, video.PartURLs, video.PartSize, item.plan.file.Data, item.plan.id, video.UploadID)
		if stopped {
			return false
		}
		if failed {
			item.status = statusFailed
			item.problem = item.plan.file.Rel + ": part upload failed"
			return true
		}
		body.Uploads = []completeUpload{{MediaID: item.plan.id, UploadID: video.UploadID, Parts: parts}}
		return s.finishFile(item, body)
	}
	if video.PresignedURL == "" {
		item.status = statusFailed
		item.problem = item.plan.file.Rel + ": no upload URL"
		return true
	}
	code, err = s.putSingle(item.plan.file, video.presigned)
	if err != nil {
		return false
	}
	if code < 200 || code >= 300 {
		item.status = statusFailed
		item.problem = fmt.Sprintf("%s: PUT returned %d", item.plan.file.Rel, code)
		return true
	}
	return s.finishFile(item, body)
}

func partCount(size, partSize int64) int {
	if partSize <= 0 {
		return -1
	}
	if size == 0 {
		return 0
	}
	return int((size + partSize - 1) / partSize)
}

func (s *studioRun) putSingle(file *studio.File, upload presigned) (int, error) {
	headers := http.Header{}
	contentType := upload.ContentType
	if contentType == "" {
		contentType = file.ContentType
	}
	headers.Set("Content-Type", contentType)
	if upload.ContentDisposition != "" {
		headers.Set("Content-Disposition", upload.ContentDisposition)
	}
	resp, err := s.client.Put(s.c.ctx, upload.PresignedURL, headers, file.Data)
	if err != nil {
		s.failTransport(http.MethodPut, file.Rel, err)
		return 0, err
	}
	return resp.Status, nil
}

func (s *studioRun) putParts(rel string, urls []string, partSize int64, data []byte, mediaID, uploadID string) ([]completePart, bool, bool) {
	parts := make([]completePart, 0, len(urls))
	for i, partURL := range urls {
		start := int64(i) * partSize
		end := start + partSize
		if start > int64(len(data)) {
			start = int64(len(data))
		}
		if end > int64(len(data)) {
			end = int64(len(data))
		}
		etag, ok, stopped := s.putPart(rel, partURL, data[start:end], mediaID, uploadID, i+1)
		if stopped {
			return nil, true, true
		}
		if !ok {
			return nil, true, false
		}
		parts = append(parts, completePart{PartNumber: i + 1, ETag: etag})
	}
	return parts, false, false
}

// putPart retries one S3 part up to three times. A 403 renews the URL once.
// A single image PUT is not retried; this function is only for parts.
func (s *studioRun) putPart(rel, partURL string, chunk []byte, mediaID, uploadID string, number int) (string, bool, bool) {
	renewed := false
	attempts := 0
	for {
		if err := s.c.ctx.Err(); err != nil {
			s.failTransport(http.MethodPut, rel, err)
			return "", false, true
		}
		attempts++
		resp, err := s.client.Put(s.c.ctx, partURL, nil, chunk)
		if err != nil {
			if s.c.ctx.Err() != nil {
				s.failTransport(http.MethodPut, rel, err)
				return "", false, true
			}
			if attempts >= 3 {
				return "", false, false
			}
			continue
		}
		if resp.Status >= 200 && resp.Status < 300 {
			tag := etagOf(resp)
			if tag != "" {
				return tag, true, false
			}
			if attempts >= 3 {
				return "", false, false
			}
			continue
		}
		if resp.Status == http.StatusForbidden && !renewed {
			next, cont := s.renewPart(mediaID, uploadID, number)
			if !cont {
				return "", false, true
			}
			partURL = next
			renewed = true
			attempts = 0
			continue
		}
		if attempts >= 3 {
			return "", false, false
		}
	}
}

func etagOf(resp *studio.Response) string {
	if resp == nil || resp.Header == nil {
		return ""
	}
	return resp.Header.Get("ETag")
}

func (s *studioRun) renewPart(mediaID, uploadID string, number int) (string, bool) {
	resp, ok := s.send(http.MethodPost, s.appPath("/media/parts"), partsBody{
		MediaID: mediaID, UploadID: uploadID, PartNumbers: []int{number},
	}, nil)
	if !ok {
		return "", false
	}
	var out struct {
		PartURLs []string `json:"partUrls"`
	}
	if err := decodeBody(resp, &out); err != nil || len(out.PartURLs) != 1 || out.PartURLs[0] == "" {
		s.assignError()
		s.stopped = true
		s.c.out.Fail(result.DiagInternalError, "POST %s did not return a part URL", s.appPath("/media/parts"))
		return "", false
	}
	return out.PartURLs[0], true
}

func (s *studioRun) finishFile(item *fileOutcome, body completeBody) bool {
	status, resp, ok := s.completeOne(body)
	if !ok {
		if resp == nil {
			return false
		}
		status = statusFailed
	}
	item.status = status
	if status == statusRejected {
		item.problem = item.plan.file.Rel + ": rejected"
	}
	if status == statusFailed {
		item.problem = item.plan.file.Rel + ": failed"
	}
	if resp != nil && (status == statusRejected || status == statusFailed) {
		s.status = resp.Status
		if code := apiCode(resp.Body); code != "" {
			s.code = code
		}
	}
	return ok
}

func (s *studioRun) completeOne(body completeBody) (string, *studio.Response, bool) {
	keep := []int{http.StatusAccepted, http.StatusUnprocessableEntity, http.StatusConflict}
	resp, ok := s.sendKeep(http.MethodPost, s.appPath("/media/complete"), body, nil, keep)
	if !ok {
		return "", resp, false
	}
	if !s.apply {
		return statusPlanned, nil, true
	}
	switch resp.Status {
	case http.StatusNoContent:
		return statusUploaded, resp, true
	case http.StatusAccepted:
		return statusScanning, resp, true
	case http.StatusUnprocessableEntity:
		return statusRejected, resp, true
	case http.StatusConflict:
		return statusFailed, resp, true
	default:
		return statusFailed, resp, true
	}
}
