package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	sjs "github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/haiven-dev/haiven-cli/internal/result"
	"github.com/haiven-dev/haiven-cli/internal/studio"
)

const (
	studioBaseURL = "https://sbx.haiven.gg/v0"
	studioTestKey = "haiven_sk_testsecretvalue_not_a_real_key"
	studioID      = "9b1c2d34-5e6f-4a7b-8c9d-0e1f2a3b4c5d"
	appID         = "4c7e9f10-2a3b-4c5d-8e9f-a0b1c2d3e4f5"
	secondAppID   = "7a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"
	otherAppID    = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	keyID         = "6a0d8c7e-1b2f-4e3d-9a8b-7c6d5e4f3a21"
	actionTag     = "11111111-1111-4111-8111-111111111111"
	roguelikeTag  = "22222222-2222-4222-8222-222222222222"
	websiteLink   = "33333333-3333-4333-8333-333333333333"
	removeMediaID = "8e2f4a6c-1d3b-4f5e-9a7c-2b4d6f8a0c1e"
	pngFile       = "\x89PNG\r\n\x1a\nrest"
	mp4File       = "\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom<\x06t\xbfmdat"
)

func init() {
	studio.Now = func() time.Time {
		return time.Date(2026, 12, 10, 9, 12, 44, 0, time.UTC)
	}
	for name, in := range studioGoldens() {
		if _, ok := goldenCases[name]; ok {
			panic("duplicate golden " + name)
		}
		goldenCases[name] = in
	}
}

func studioEnv() map[string]string {
	return map[string]string{StudioKeyEnv: studioTestKey}
}

func boundSelf() string {
	app := fmt.Sprintf(`{"id":%q,"publicId":100427,"name":"Star Drift"}`, appID)
	return selfDoc(app, `["app.edit"]`)
}

func wideSelf() string {
	return selfDoc("null", `["studio.manage_app","app.edit"]`)
}

func selfDoc(app, perms string) string {
	return fmt.Sprintf(`{"id":%q,"name":"Upload","prefix":"haiven_sk_3f9a1c2e","studio":{"id":%q,"name":"Astrotechs"},"app":%s,"permissions":%s,"expiresAt":"2027-03-10T09:00:00Z"}`, keyID, studioID, app, perms)
}

const steamDoc = `{"name":"Star Drift","publisher":["Astrotechs"],"shortDescription":"A space roguelike.","longDescription":"Drift.","headerImage":"https://cdn.example/header.jpg","screenShots":[{"path_full":"https://cdn.example/shot.jpg"}],"videos":[{"thumbnail":"https://cdn.example/thumb.jpg","hls_h264":"https://cdn.example/v.m3u8","dash_h264":"https://cdn.example/v.mpd","dash_av1":"https://cdn.example/v-av1.mpd"}]}`

const updateGameFile = `schema = "haiven.dev/studio-game/v1"
game_id = "4c7e9f10-2a3b-4c5d-8e9f-a0b1c2d3e4f5"
name = "Star Drift"
publishers = ["A"]
short_description = "A roguelike in orbit."
tags = ["Action", "Roguelike"]

[[links]]
type = "website"
link = "https://stardrift.example"

[[requirements]]
platform = "windows"
level = "minimum"
os = "Windows 10"
`

const oldAppDoc = `{"name":"Star Drift","publishers":["A"],"shortDescription":"old","longDescription":""}`

const newAppDoc = `{"name":"Star Drift","publishers":["A"],"shortDescription":"A roguelike in orbit.","longDescription":""}`

const catalogDoc = `[{"id":"11111111-1111-4111-8111-111111111111","name":"Action"},{"id":"22222222-2222-4222-8222-222222222222","name":"Roguelike"}]`

const oldTagsDoc = `[{"id":"11111111-1111-4111-8111-111111111111","name":"Action"}]`

const newTagsDoc = `[{"id":"11111111-1111-4111-8111-111111111111","name":"Action"},{"id":"22222222-2222-4222-8222-222222222222","name":"Roguelike"}]`

const oldLinksDoc = `[{"id":"33333333-3333-4333-8333-333333333333","linkType":"website","link":"https://old.example"}]`

const newLinksDoc = `[{"id":"33333333-3333-4333-8333-333333333333","linkType":"website","link":"https://stardrift.example"}]`

const oldReqDoc = `[{"osCode":"windows","reqType":"minimum","osDescription":"Windows 8"},{"osCode":"linux","reqType":"minimum","osDescription":"Linux"}]`

const newReqDoc = `[{"osCode":"windows","reqType":"minimum","osDescription":"Windows 10"},{"osCode":"linux","reqType":"minimum","osDescription":"Linux"}]`

type studioHit struct {
	Method   string
	Path     string
	RawQuery string
	Body     string
	Auth     string
	Headers  http.Header
}

// studioFake answers the upload routes. denyWrites panics on anything but GET,
// so a preview golden cannot record a write that was actually sent.
type studioFake struct {
	wide           bool
	selfBody       string
	selfStatus     int
	appBody        string
	catalogBody    string
	tagsBody       string
	linksBody      string
	reqBody        string
	mediaBody      string
	steamBody      string
	completeStatus int
	completeBody   string
	completePlan   []int
	completeN      int
	putStatus      int
	putPlan        []int
	putN           int
	partSize       int64
	multipart      bool
	creates        int
	denyWrites     bool
	err            error
	putErr         error
	partErr        error
	hits           []studioHit
}

func (f *studioFake) RoundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	if r.Body != nil {
		var err error
		body, err = io.ReadAll(r.Body)
		if err != nil {
			panic(err)
		}
	}
	f.hits = append(f.hits, studioHit{
		Method: r.Method, Path: r.URL.Path, RawQuery: r.URL.RawQuery,
		Body: string(body), Auth: r.Header.Get("Authorization"), Headers: r.Header.Clone(),
	})
	if strings.HasPrefix(r.URL.Path, "/v0/") {
		if err := studio.ValidateRequest(r.Method, strings.TrimPrefix(r.URL.Path, "/v0"), r.URL.Query(), body); err != nil {
			panic(err)
		}
	}
	if got := r.Header.Get("User-Agent"); got != "haiven-cli/"+testVersion {
		panic("user agent " + got)
	}
	if f.err != nil {
		return nil, f.err
	}
	if r.Method == http.MethodPut && f.partErr != nil && strings.Contains(r.URL.Path, "/parts/") {
		return nil, f.partErr
	}
	if r.Method == http.MethodPut && f.putErr != nil && !strings.Contains(r.URL.Path, "/parts/") {
		return nil, f.putErr
	}
	status, payload, hdr := f.answer(r, body)
	if hdr == nil {
		hdr = make(http.Header)
	}
	return &http.Response{
		StatusCode:    status,
		Header:        hdr,
		Body:          io.NopCloser(strings.NewReader(payload)),
		ContentLength: int64(len(payload)),
		Request:       r,
	}, nil
}

func (f *studioFake) answer(r *http.Request, body []byte) (int, string, http.Header) {
	if f.denyWrites && r.Method != http.MethodGet {
		panic("write sent during preview: " + r.Method + " " + r.URL.Path)
	}
	path := r.URL.Path
	app := "/v0/studios/" + studioID + "/apps/" + appID
	switch {
	case r.Method == http.MethodPut:
		f.noAuth(r)
		return f.put(r), "", etagHeader()
	case r.Method == http.MethodGet && path == "/v0/studios/keys/self":
		f.needAuth(r)
		if f.selfStatus != 0 {
			text := f.selfBody
			if text == "" {
				text = `{"code":"unauthorized"}`
			}
			return f.selfStatus, text, jsonHeader()
		}
		return http.StatusOK, f.self(), jsonHeader()
	case r.Method == http.MethodGet && path == "/v0/studios/apps/steam/import":
		f.needAuth(r)
		text := f.steamBody
		if text == "" {
			text = steamDoc
		}
		return http.StatusOK, text, jsonHeader()
	case r.Method == http.MethodGet && path == "/v0/apps/tags":
		f.noAuth(r)
		return http.StatusOK, or(f.catalogBody, catalogDoc), jsonHeader()
	case path == app+"/tags":
		f.needAuth(r)
		if r.Method == http.MethodGet {
			return http.StatusOK, or(f.tagsBody, "[]"), jsonHeader()
		}
		return http.StatusNoContent, "", nil
	case path == app+"/external-links":
		f.needAuth(r)
		if r.Method == http.MethodGet {
			return http.StatusOK, or(f.linksBody, "[]"), jsonHeader()
		}
		if r.Method == http.MethodDelete {
			return http.StatusNoContent, "", nil
		}
		return http.StatusOK, newLinksDoc, jsonHeader()
	case path == app+"/requirements":
		f.needAuth(r)
		if r.Method == http.MethodGet {
			return http.StatusOK, or(f.reqBody, "[]"), jsonHeader()
		}
		return http.StatusOK, "[]", jsonHeader()
	case path == app+"/media/parts" && r.Method == http.MethodPost:
		f.needAuth(r)
		return http.StatusOK, `{"partUrls":["https://uploads.example.test/parts/1b"]}`, jsonHeader()
	case path == app+"/media/complete" && r.Method == http.MethodPost:
		f.needAuth(r)
		status := f.completeStatus
		if len(f.completePlan) > 0 {
			status = f.completePlan[f.completeN]
			f.completeN++
		}
		if status == 0 {
			status = http.StatusNoContent
		}
		return status, f.completeText(status), jsonHeader()
	case path == app+"/media":
		f.needAuth(r)
		switch r.Method {
		case http.MethodGet:
			return http.StatusOK, or(f.mediaBody, "{}"), jsonHeader()
		case http.MethodPost:
			return http.StatusOK, f.presign(body), jsonHeader()
		case http.MethodDelete:
			return http.StatusNoContent, "", nil
		}
	case path == app && (r.Method == http.MethodGet || r.Method == http.MethodPatch):
		f.needAuth(r)
		if r.Method == http.MethodGet {
			return http.StatusOK, f.app(), jsonHeader()
		}
		return http.StatusOK, `{}`, jsonHeader()
	case path == "/v0/studios/"+studioID+"/apps" && r.Method == http.MethodPost:
		f.needAuth(r)
		f.creates++
		id := appID
		if f.creates > 1 {
			id = secondAppID
		}
		return http.StatusOK, fmt.Sprintf(`{"id":%q,"name":"Star Drift"}`, id), jsonHeader()
	}
	panic("no route " + r.Method + " " + path)
}

func (f *studioFake) put(r *http.Request) int {
	if strings.Contains(r.URL.Path, "/parts/") && len(f.putPlan) > 0 {
		if f.putN >= len(f.putPlan) {
			panic("extra part PUT")
		}
		status := f.putPlan[f.putN]
		f.putN++
		return status
	}
	if f.putStatus != 0 {
		return f.putStatus
	}
	return http.StatusOK
}

func (f *studioFake) completeText(status int) string {
	if f.completeBody != "" {
		return f.completeBody
	}
	switch status {
	case http.StatusAccepted:
		return `{"status":"scanning"}`
	case http.StatusUnprocessableEntity:
		return `{"code":"media_rejected"}`
	case http.StatusConflict:
		return `{"code":"upload_missing"}`
	default:
		return ""
	}
}

func (f *studioFake) self() string {
	if f.selfBody != "" {
		return f.selfBody
	}
	if f.wide {
		return wideSelf()
	}
	return boundSelf()
}

func (f *studioFake) app() string {
	if f.appBody != "" {
		return f.appBody
	}
	return `{"name":"Star Drift","publishers":["A"],"shortDescription":"A space roguelike.","longDescription":""}`
}

func (f *studioFake) presign(body []byte) string {
	var doc mediaPost
	if err := json.Unmarshal(body, &doc); err != nil {
		panic(err)
	}
	media := map[string]any{}
	putArt := func(name string, item *storeArtBody) {
		if item == nil {
			return
		}
		media[name] = map[string]string{
			"id": removeMediaID, "presignedUrl": "https://uploads.example.test/" + name,
			"contentType": "image/png", "contentDisposition": "inline",
		}
	}
	putArt("heroImage", doc.HeroImage)
	putArt("square", doc.Square)
	putArt("landscape", doc.Landscape)
	putArt("portrait", doc.Portrait)
	if len(doc.Screenshots) > 0 {
		shots := make([]any, len(doc.Screenshots))
		for i, shot := range doc.Screenshots {
			id := removeMediaID
			if shot.DisplayOrder != 0 {
				id = fmt.Sprintf("00000000-0000-4000-8000-%012d", shot.DisplayOrder)
			}
			shots[i] = map[string]any{
				"id": id, "presignedUrl": fmt.Sprintf("https://uploads.example.test/shot/%d", shot.DisplayOrder),
				"contentType": "image/png", "contentDisposition": "inline", "displayOrder": shot.DisplayOrder,
			}
		}
		slices.Reverse(shots)
		media["screenshots"] = shots
	}
	if len(doc.Videos) > 0 {
		video := doc.Videos[0]
		row := map[string]any{
			"id":                          removeMediaID,
			"contentType":                 "video/mp4",
			"contentDisposition":          "inline",
			"thumbnailID":                 "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
			"thumbnailPresignedUrl":       "https://uploads.example.test/thumb",
			"thumbnailContentType":        "image/png",
			"thumbnailContentDisposition": "inline",
		}
		if f.multipart {
			size := f.partSize
			if size <= 0 {
				size = video.FileSize
			}
			if size <= 0 {
				size = 1
			}
			n := int((video.FileSize + size - 1) / size)
			if n < 1 {
				n = 1
			}
			urls := make([]string, n)
			for i := range urls {
				urls[i] = fmt.Sprintf("https://uploads.example.test/parts/%d", i+1)
			}
			row["uploadId"] = "up-1"
			row["partSize"] = size
			row["partUrls"] = urls
		} else {
			row["presignedUrl"] = "https://uploads.example.test/video"
		}
		media["videos"] = []any{row}
	}
	raw, err := json.Marshal(map[string]any{"media": media})
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func (f *studioFake) needAuth(r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+studioTestKey {
		panic("missing studio key on " + r.URL.Path)
	}
}

func (f *studioFake) noAuth(r *http.Request) {
	if r.Header.Get("Authorization") != "" {
		panic("unexpected authorization on " + r.URL.Path)
	}
}

func (f *studioFake) count(method, path string) int {
	n := 0
	for _, hit := range f.hits {
		if hit.Method == method && hit.Path == path {
			n++
		}
	}
	return n
}

func jsonHeader() http.Header {
	h := make(http.Header)
	h.Set("Content-Type", "application/json")
	return h
}

func etagHeader() http.Header {
	h := make(http.Header)
	h.Set("ETag", `"v1"`)
	return h
}

func or(v, fallback string) string {
	if v != "" {
		return v
	}
	return fallback
}

type refuseNet struct{}

func (refuseNet) RoundTrip(r *http.Request) (*http.Response, error) {
	panic("studio command sent " + r.Method + " " + r.URL.String())
}

func studioGoldens() map[string]invocation {
	base := []string{"--base-url", studioBaseURL, "--json"}
	with := func(args []string, f *studioFake, files fixture) invocation {
		return invocation{args: args, http: f, env: studioEnv(), files: files}
	}
	png := fixture{"press/shot.png": pngFile}
	game := fixture{"game.toml": updateGameFile}
	return map[string]invocation{
		"studio-whoami":                    with(append([]string{"studio", "whoami"}, base...), &studioFake{denyWrites: true}, nil),
		"studio-whoami-refused":            with(append([]string{"studio", "whoami"}, base...), &studioFake{selfStatus: 401, selfBody: `{"code":"unauthorized"}`}, nil),
		"studio-target-missing":            {args: []string{"studio", "whoami", "--json"}, http: refuseNet{}, env: studioEnv()},
		"studio-target-insecure":           {args: []string{"studio", "whoami", "--base-url", "http://example.com", "--json"}, http: refuseNet{}, env: studioEnv()},
		"studio-key-missing":               {args: append([]string{"studio", "whoami"}, base...), http: refuseNet{}},
		"studio-confirmation-required":     {args: append([]string{"studio", "game", "create", "--name", "Star Drift"}, base...), http: refuseNet{}, env: studioEnv()},
		"studio-game-required":             with(append([]string{"studio", "media", "list"}, base...), &studioFake{wide: true, denyWrites: true}, nil),
		"studio-forbidden":                 with(append([]string{"studio", "whoami"}, base...), &studioFake{selfStatus: 403, selfBody: `{"code":"forbidden"}`}, nil),
		"studio-forbidden-game":            with(append([]string{"studio", "media", "list", "--game", otherAppID}, base...), &studioFake{denyWrites: true}, nil),
		"studio-game-file-invalid":         {args: append([]string{"studio", "game", "update", "--file", "game.toml"}, base...), http: refuseNet{}, env: studioEnv(), files: fixture{"game.toml": "schema = \"nope\"\ngame_id = \"\"\n"}},
		"studio-media-file-invalid":        {args: append([]string{"studio", "media", "upload", "--kind", "screenshot", "press/note.txt"}, base...), http: refuseNet{}, env: studioEnv(), files: fixture{"press/note.txt": "hello"}},
		"studio-game-invalid-flag":         {args: append([]string{"studio", "game", "set", "name", "--game", "nope"}, base...), http: refuseNet{}, env: studioEnv()},
		"studio-game-set-preview":          with(append([]string{"studio", "game", "set", "short-description", "--value", "A roguelike in orbit.", "--preview"}, base...), &studioFake{denyWrites: true}, nil),
		"studio-game-set-apply":            with(append([]string{"studio", "game", "set", "short-description", "--value", "A roguelike in orbit.", "--yes"}, base...), &studioFake{}, nil),
		"studio-game-set-noop":             with(append([]string{"studio", "game", "set", "short-description", "--value", "A space roguelike.", "--yes"}, base...), &studioFake{denyWrites: true}, nil),
		"studio-game-create-preview":       with(append([]string{"studio", "game", "create", "--name", "Star Drift", "--preview"}, base...), &studioFake{wide: true, denyWrites: true}, nil),
		"studio-game-create-apply":         with(append([]string{"studio", "game", "create", "--name", "Star Drift", "--yes"}, base...), &studioFake{wide: true}, nil),
		"studio-game-import-preview":       with(append([]string{"studio", "game", "import-steam", "--steam-id", "1234560", "--out", "game.toml", "--preview"}, base...), &studioFake{denyWrites: true}, nil),
		"studio-game-import-apply":         with(append([]string{"studio", "game", "import-steam", "--steam-id", "1234560", "--out", "game.toml", "--yes"}, base...), &studioFake{denyWrites: true}, nil),
		"studio-game-update-preview":       with(append([]string{"studio", "game", "update", "--file", "game.toml", "--preview"}, base...), &studioFake{denyWrites: true, appBody: oldAppDoc, tagsBody: oldTagsDoc, linksBody: oldLinksDoc, reqBody: oldReqDoc}, game),
		"studio-game-update-apply":         with(append([]string{"studio", "game", "update", "--file", "game.toml", "--yes"}, base...), &studioFake{appBody: oldAppDoc, tagsBody: oldTagsDoc, linksBody: oldLinksDoc, reqBody: oldReqDoc}, game),
		"studio-game-requirements-preview": with(append([]string{"studio", "game", "requirements", "set", "--platform", "windows", "--level", "minimum", "--os", "Windows 10", "--preview"}, base...), &studioFake{denyWrites: true, reqBody: `[{"osCode":"windows","reqType":"minimum","osDescription":"Windows 8"}]`}, nil),
		"studio-game-requirements-apply":   with(append([]string{"studio", "game", "requirements", "set", "--platform", "windows", "--level", "minimum", "--os", "Windows 10", "--yes"}, base...), &studioFake{reqBody: `[{"osCode":"windows","reqType":"minimum","osDescription":"Windows 8"}]`}, nil),
		"studio-media-list":                with(append([]string{"studio", "media", "list"}, base...), &studioFake{denyWrites: true, mediaBody: `{"screenshots":[{"id":"8e2f4a6c-1d3b-4f5e-9a7c-2b4d6f8a0c1e","displayOrder":0}]}`}, nil),
		"studio-media-upload-preview":      with(append([]string{"studio", "media", "upload", "--kind", "screenshot", "--preview", "press/shot.png"}, base...), &studioFake{denyWrites: true}, png),
		"studio-media-upload-apply":        with(append([]string{"studio", "media", "upload", "--kind", "screenshot", "--yes", "press/shot.png"}, base...), &studioFake{}, png),
		"studio-media-upload-scanning":     with(append([]string{"studio", "media", "upload", "--kind", "screenshot", "--yes", "press/shot.png"}, base...), &studioFake{completeStatus: http.StatusAccepted}, png),
		"studio-media-upload-rejected":     with(append([]string{"studio", "media", "upload", "--kind", "screenshot", "--yes", "press/shot.png"}, base...), &studioFake{completeStatus: http.StatusUnprocessableEntity}, png),
		"studio-media-upload-conflict":     with(append([]string{"studio", "media", "upload", "--kind", "screenshot", "--yes", "press/shot.png"}, base...), &studioFake{completeStatus: http.StatusConflict}, png),
		"studio-media-remove-preview":      with(append([]string{"studio", "media", "remove", "--preview", removeMediaID}, base...), &studioFake{denyWrites: true}, nil),
		"studio-media-remove-apply":        with(append([]string{"studio", "media", "remove", "--yes", removeMediaID}, base...), &studioFake{}, nil),
		"studio-api-http-error":            with(append([]string{"studio", "whoami"}, base...), &studioFake{selfStatus: 500, selfBody: `{"code":"internal_error"}`}, nil),
		"studio-api-unreachable":           with(append([]string{"studio", "whoami"}, base...), &studioFake{err: errors.New("dial tcp: connection refused")}, nil),
	}
}

func runAt(root string, args []string, env map[string]string, rt http.RoundTripper) ran {
	var stdout, stderr bytes.Buffer
	exit := Run(context.Background(), Env{
		Stdin:   strings.NewReader(""),
		Stdout:  &stdout,
		Stderr:  &stderr,
		Getenv:  func(k string) string { return env[k] },
		Cwd:     root,
		Version: testVersion,
		GOOS:    "linux",
		GOARCH:  "amd64",
		HTTP:    rt,
	}, args)
	return ran{exit: exit, stdout: stdout.String(), stderr: stderr.String()}
}

type envView struct {
	OK          bool                `json:"ok"`
	Code        string              `json:"code"`
	Data        json.RawMessage     `json:"data"`
	Diagnostics []result.Diagnostic `json:"diagnostics"`
	Next        []string            `json:"next"`
}

func viewEnv(t *testing.T, stdout string) envView {
	t.Helper()
	var env envView
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("stdout: %v\n%s", err, stdout)
	}
	return env
}

func dataMap(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestEveryCommandDeclaresEffects(t *testing.T) {
	writes := map[string]bool{
		"sdk fake-server": true, "sdk demo open": true, "sdk demo build": true, "sdk demo register": true,
		"sdk starter create": true, "sdk starter integrate": true, "sdk starter run": true,
		"studio game create": true, "studio game import-steam": true, "studio game update": true,
		"studio game set": true, "studio game requirements set": true, "studio media upload": true,
		"studio media remove":  true,
		"studio game tags add": true, "studio game tags remove": true,
		"studio game links add": true, "studio game links update": true, "studio game links remove": true,
	}
	destructive := map[string]bool{
		"studio game update": true, "studio media remove": true,
		"studio game tags remove": true, "studio game links remove": true,
	}
	for _, c := range commands {
		if c.inputs == nil || c.inputs["type"] != "object" || c.inputs["additionalProperties"] != false {
			t.Errorf("%s inputs are not an object schema: %#v", c.name, c.inputs)
		}
		if c.writes != writes[c.name] {
			t.Errorf("%s writes=%v", c.name, c.writes)
		}
		if c.destructive != destructive[c.name] {
			t.Errorf("%s destructive=%v", c.name, c.destructive)
		}
	}
}

func TestStudioTimeouts(t *testing.T) {
	if studio.APITimeout != 60*time.Second || studio.PutTimeout != 10*time.Minute {
		t.Fatalf("api %s put %s", studio.APITimeout, studio.PutTimeout)
	}
	if studio.VideoMaxBytes() != 375_000_000 {
		t.Fatal(studio.VideoMaxBytes())
	}
}

func TestKeyIsNeverPrinted(t *testing.T) {
	f := &studioFake{denyWrites: true}
	got := invocation{args: []string{"studio", "whoami", "--base-url", studioBaseURL, "--json"}, http: f, env: studioEnv()}.run(t)
	if got.exit != 0 || strings.Contains(got.stdout, studioTestKey) || strings.Contains(got.stderr, studioTestKey) {
		t.Fatalf("exit %d stdout %s", got.exit, got.stdout)
	}
	if !strings.Contains(got.stdout, "haiven_sk_3f9a1c2e") {
		t.Fatalf("prefix missing: %s", got.stdout)
	}
	preview := invocation{
		args: []string{"studio", "game", "create", "--name", "Star Drift", "--base-url", studioBaseURL, "--preview", "--json"},
		http: &studioFake{wide: true, denyWrites: true}, env: studioEnv(),
	}.run(t)
	if preview.exit != 0 || strings.Contains(preview.stdout, studioTestKey) {
		t.Fatalf("preview exit %d stdout %s", preview.exit, preview.stdout)
	}
	leaked := &studioFake{err: errors.New("dial " + studioTestKey)}
	hidden := invocation{args: []string{"studio", "whoami", "--base-url", studioBaseURL, "--json"}, http: leaked, env: studioEnv()}.run(t)
	if strings.Contains(hidden.stdout, studioTestKey) || !strings.Contains(hidden.stdout, "[redacted]") {
		t.Fatalf("transport error was not redacted: %s", hidden.stdout)
	}
	tokenOnly := invocation{
		args: []string{"studio", "whoami", "--base-url", studioBaseURL, "--json"},
		http: refuseNet{}, env: map[string]string{TokenEnv: studioTestKey},
	}.run(t)
	if tokenOnly.exit != int(result.ExitUsage) || !strings.Contains(tokenOnly.stdout, string(result.DiagStudioKeyMissing)) || strings.Contains(tokenOnly.stdout, studioTestKey) {
		t.Fatalf("token was treated as a studio key: exit %d stdout %s", tokenOnly.exit, tokenOnly.stdout)
	}
}

func TestStudioBaseURLRules(t *testing.T) {
	ok := func(base string) {
		t.Helper()
		got := invocation{
			args: []string{"studio", "whoami", "--base-url", base, "--json"},
			http: &studioFake{denyWrites: true}, env: studioEnv(),
		}.run(t)
		if got.exit != 0 {
			t.Fatalf("%s exit %d stdout %s", base, got.exit, got.stdout)
		}
	}
	ok("http://127.0.0.1:9/v0")
	ok("http://localhost:9/v0/")
	ok("https://127.0.0.1/v0")
	bad := func(base, code string, contract bool) {
		t.Helper()
		got := invocation{
			args: []string{"studio", "whoami", "--base-url", base, "--json"},
			http: refuseNet{}, env: studioEnv(),
		}.run(t)
		env := viewEnv(t, got.stdout)
		if got.exit == 0 || !strings.Contains(got.stdout, code) {
			t.Fatalf("%s exit %d stdout %s", base, got.exit, got.stdout)
		}
		doc := dataMap(t, env.Data)
		_, has := doc["contract"]
		if has != contract {
			t.Fatalf("%s contract present=%v data %s", base, has, env.Data)
		}
	}
	bad("http://example.com/v0", string(result.DiagStudioTargetInsecure), true)
	bad("http://[::1]/v0", string(result.DiagStudioTargetInsecure), true)
	bad("http://user:pass@127.0.0.1/v0", string(result.DiagInvalidFlag), false)
}

func TestImportSteamRefusesOverwrite(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "game.toml"), []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	args := []string{"studio", "game", "import-steam", "--steam-id", "1234560", "--out", "game.toml", "--base-url", studioBaseURL, "--yes", "--json"}
	got := runAt(root, args, studioEnv(), refuseNet{})
	env := viewEnv(t, got.stdout)
	if got.exit != int(result.ExitCheckFailed) || env.Diagnostics[0].Code != result.DiagStudioGameFileInvalid || env.Diagnostics[0].Fix != "Choose a path that does not exist." {
		t.Fatalf("exit %d stdout %s", got.exit, got.stdout)
	}
	preview := runAt(root, []string{"studio", "game", "import-steam", "--steam-id", "1234560", "--out", "game.toml", "--base-url", studioBaseURL, "--preview", "--json"}, studioEnv(), &studioFake{denyWrites: true})
	file, _ := dataMap(t, viewEnv(t, preview.stdout).Data)["file"].(string)
	if preview.exit != 0 || !strings.Contains(file, "game_id = \"\"") || !strings.Contains(file, "https://cdn.example/header.jpg") || strings.Contains(file, studioTestKey) {
		t.Fatalf("preview exit %d file %q stdout %s", preview.exit, file, preview.stdout)
	}
	text, err := os.ReadFile(filepath.Join(root, "game.toml"))
	if err != nil || string(text) != "old\n" {
		t.Fatalf("preview wrote the file: %q %v", text, err)
	}
}

func TestGameCreateSecondRunMakesAnotherDraft(t *testing.T) {
	f := &studioFake{wide: true}
	args := []string{"studio", "game", "create", "--name", "Star Drift", "--base-url", studioBaseURL, "--yes", "--json"}
	first := invocation{args: args, http: f, env: studioEnv()}.run(t)
	second := invocation{args: args, http: f, env: studioEnv()}.run(t)
	if first.exit != 0 || second.exit != 0 || !strings.Contains(first.stdout, appID) || !strings.Contains(second.stdout, secondAppID) {
		t.Fatalf("first %s\nsecond %s", first.stdout, second.stdout)
	}
	if f.count(http.MethodPost, "/v0/studios/"+studioID+"/apps") != 2 {
		t.Fatalf("posts %d", f.creates)
	}
}

func TestGameUpdateSecondRunSendsNothing(t *testing.T) {
	args := []string{"studio", "game", "update", "--file", "game.toml", "--base-url", studioBaseURL, "--yes", "--json"}
	files := fixture{"game.toml": strings.Replace(updateGameFile, `link = "https://stardrift.example"`, `link = "http://WWW.StarDrift.example:443/?source=studio#news"

[[links]]
type = "discord"
link = "https://discord.gg/StarDrift"
label = "Community"

[[links]]
type = "store"
link = "https://store.steampowered.com/app/1234560/"
label = "Steam"`, 1)}
	firstAPI := &studioFake{appBody: oldAppDoc, tagsBody: oldTagsDoc, linksBody: oldLinksDoc, reqBody: oldReqDoc}
	first := invocation{args: args, files: files, http: firstAPI, env: studioEnv()}.run(t)
	if first.exit != 0 || !strings.Contains(first.stdout, "kept_requirements") || !strings.Contains(first.stdout, "linux") {
		t.Fatalf("first exit %d stdout %s", first.exit, first.stdout)
	}
	app := "/v0/studios/" + studioID + "/apps/" + appID
	if firstAPI.count(http.MethodPatch, app) != 1 || firstAPI.count(http.MethodPost, app+"/tags") != 1 ||
		firstAPI.count(http.MethodPatch, app+"/external-links") != 1 || firstAPI.count(http.MethodPost, app+"/external-links") != 1 ||
		firstAPI.count(http.MethodPost, app+"/requirements") != 1 {
		t.Fatalf("writes %#v", firstAPI.hits)
	}
	if firstAPI.count(http.MethodDelete, app+"/tags") != 0 || firstAPI.count(http.MethodDelete, app+"/external-links") != 0 {
		t.Fatalf("unexpected delete %#v", firstAPI.hits)
	}
	const savedLinks = `[
		{"id":"33333333-3333-4333-8333-333333333333","linkType":"website","link":"https://stardrift.example"},
		{"id":"44444444-4444-4444-8444-444444444444","linkType":"discord","link":"https://discord.gg/StarDrift"},
		{"id":"55555555-5555-4555-8555-555555555555","linkType":"store","link":"https://store.steampowered.com/app/1234560","label":"Steam"}
	]`
	for _, mode := range []string{"--preview", "--yes"} {
		t.Run(mode, func(t *testing.T) {
			api := &studioFake{denyWrites: mode == "--preview", appBody: newAppDoc, tagsBody: newTagsDoc, linksBody: savedLinks, reqBody: newReqDoc}
			repeat := slices.Clone(args)
			repeat[len(repeat)-2] = mode
			got := invocation{args: repeat, files: files, http: api, env: studioEnv()}.run(t)
			doc := dataMap(t, viewEnv(t, got.stdout).Data)
			requests, ok := doc["requests"].([]any)
			if got.exit != 0 || doc["applied"] != false || !ok || len(requests) != 0 || len(api.hits) == 0 {
				t.Fatalf("exit %d, hits %d: %s", got.exit, len(api.hits), got.stdout)
			}
			for _, hit := range api.hits {
				if hit.Method != http.MethodGet {
					t.Fatalf("sent %s %s", hit.Method, hit.Path)
				}
			}
			if !strings.Contains(got.stdout, "linux") {
				t.Fatal(got.stdout)
			}
		})
	}
}

func TestGameUpdateStoreLabelChangeKeepsLinkID(t *testing.T) {
	label := "Old label"
	adds, patches, deletes := linkDiff(
		[]studioGameLink{{Type: "store", Link: "https://Store.Example/Game%3FName/?tracking=1", Label: "New label"}},
		[]remoteLink{{ID: "store-id", Type: "store", Link: "https://store.example/Game?Name", Label: &label}},
	)
	if len(adds) != 0 || len(deletes) != 0 || len(patches) != 1 ||
		patches[0].ID != "store-id" || patches[0].Label == nil || *patches[0].Label != "New label" {
		t.Fatalf("adds %#v, patches %#v, deletes %#v", adds, patches, deletes)
	}
}

func TestNoRetryOnAPIWrite(t *testing.T) {
	f := &studioFake{wide: true, selfBody: wideSelf()}
	// The create POST is answered once, with 500, by swapping the route status
	// through a one-shot wrapper around studioFake.
	once := &statusOnce{inner: f, method: http.MethodPost, status: 500, body: `{"code":"internal_error"}`}
	got := invocation{
		args: []string{"studio", "game", "create", "--name", "Star Drift", "--base-url", studioBaseURL, "--yes", "--json"},
		http: once, env: studioEnv(),
	}.run(t)
	if got.exit != int(result.ExitCheckFailed) || once.posts != 1 || !strings.Contains(got.stdout, "answered") || !strings.Contains(got.stdout, "internal_error") {
		t.Fatalf("posts %d exit %d stdout %s", once.posts, got.exit, got.stdout)
	}
}

// statusOnce lets one matching request return a fixed status and forwards the rest.
type statusOnce struct {
	inner  *studioFake
	method string
	status int
	body   string
	posts  int
}

func (s *statusOnce) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method == s.method && strings.HasSuffix(r.URL.Path, "/apps") {
		s.posts++
		if s.posts == 1 {
			var body []byte
			if r.Body != nil {
				body, _ = io.ReadAll(r.Body)
			}
			if err := studio.ValidateRequest(r.Method, strings.TrimPrefix(r.URL.Path, "/v0"), r.URL.Query(), body); err != nil {
				panic(err)
			}
			return &http.Response{
				StatusCode: s.status, Header: jsonHeader(),
				Body: io.NopCloser(strings.NewReader(s.body)), Request: r,
			}, nil
		}
	}
	return s.inner.RoundTrip(r)
}

func TestMediaUploadSkipRule(t *testing.T) {
	sum := sha256.Sum256([]byte(pngFile))
	hexSum := hex.EncodeToString(sum[:])
	line := fmt.Sprintf(`{"schema":"haiven.dev/studio-provenance/v1","recorded_at":"2026-12-10T09:12:44Z","game_id":%q,"media_kind":"screenshot","media_id":%q,"status":"uploaded","file":"press/shot.png","sha256":%q,"source":"developer_disk","source_ref":"press/shot.png","consent_record":"","key_id":%q}`, appID, removeMediaID, hexSum, keyID)
	files := fixture{
		"press/shot.png":   pngFile,
		"provenance.jsonl": line + "\n",
	}
	f := &studioFake{denyWrites: true, mediaBody: fmt.Sprintf(`{"screenshots":[{"id":%q,"displayOrder":2}]}`, removeMediaID)}
	got := invocation{
		args:  []string{"studio", "media", "upload", "--kind", "screenshot", "--yes", "--base-url", studioBaseURL, "--json", "press/shot.png"},
		files: files, http: f, env: studioEnv(),
	}.run(t)
	if got.exit != 0 || !strings.Contains(got.stdout, `"status": "skipped"`) || strings.Contains(got.stdout, `"method"`) {
		t.Fatalf("exit %d hits %#v stdout %s", got.exit, f.hits, got.stdout)
	}
	for _, hit := range f.hits {
		if hit.Method != http.MethodGet {
			t.Fatalf("skip sent %s %s", hit.Method, hit.Path)
		}
	}
}

func TestMediaUploadRecordsScanning(t *testing.T) {
	sum := sha256.Sum256([]byte(pngFile))
	hexSum := hex.EncodeToString(sum[:])
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "press"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "press", "shot.png"), []byte(pngFile), 0o644); err != nil {
		t.Fatal(err)
	}
	line := fmt.Sprintf(`{"schema":"haiven.dev/studio-provenance/v1","recorded_at":"2026-12-10T09:00:00Z","game_id":%q,"media_kind":"screenshot","media_id":%q,"status":"scanning","file":"press/shot.png","sha256":%q,"source":"developer_disk","source_ref":"press/shot.png","consent_record":"","key_id":%q}`, appID, removeMediaID, hexSum, keyID)
	if err := os.WriteFile(filepath.Join(root, "provenance.jsonl"), []byte(line+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := &studioFake{completeStatus: http.StatusNoContent}
	got := runAt(root, []string{"studio", "media", "upload", "--kind", "screenshot", "--yes", "--base-url", studioBaseURL, "--json", "press/shot.png"}, studioEnv(), f)
	if got.exit != 0 || !strings.Contains(got.stdout, `"status": "uploaded"`) {
		t.Fatalf("exit %d stdout %s", got.exit, got.stdout)
	}
	app := "/v0/studios/" + studioID + "/apps/" + appID
	if f.count(http.MethodPost, app+"/media") != 0 || f.count(http.MethodPost, app+"/media/complete") != 1 {
		t.Fatalf("hits %#v", f.hits)
	}
	raw, err := os.ReadFile(filepath.Join(root, "provenance.jsonl"))
	if err != nil || strings.Count(string(raw), "\n") != 2 || strings.Contains(string(raw), studioTestKey) {
		t.Fatalf("provenance %q %v", raw, err)
	}
}

func TestMediaUploadPartRetryAndFailure(t *testing.T) {
	root := writeVideo(t)
	f := &studioFake{multipart: true, putPlan: []int{403, 403, 403, 403}}
	got := runAt(root, videoArgs(), studioEnv(), f)
	app := "/v0/studios/" + studioID + "/apps/" + appID
	if got.exit != int(result.ExitCheckFailed) || f.putN != 4 || f.count(http.MethodPost, app+"/media/parts") != 1 {
		t.Fatalf("puts %d renews %d exit %d stdout %s", f.putN, f.count(http.MethodPost, app+"/media/parts"), got.exit, got.stdout)
	}
	if !strings.Contains(got.stdout, "part upload failed") || strings.Contains(got.stdout, "uploads.example.test") || strings.Contains(got.stdout, studioTestKey) {
		t.Fatalf("stdout %s", got.stdout)
	}
	root = writeVideo(t)
	hard := &studioFake{multipart: true, putPlan: []int{500, 500, 500}}
	got = runAt(root, videoArgs(), studioEnv(), hard)
	if got.exit != int(result.ExitCheckFailed) || hard.putN != 3 || hard.count(http.MethodPost, app+"/media/parts") != 0 {
		t.Fatalf("puts %d exit %d stdout %s", hard.putN, got.exit, got.stdout)
	}
	root = writeVideo(t)
	transport := &studioFake{multipart: true, partErr: errors.New("dial part")}
	got = runAt(root, videoArgs(), studioEnv(), transport)
	partPUTs := 0
	for _, hit := range transport.hits {
		if hit.Method == http.MethodPut && strings.Contains(hit.Path, "/parts/") {
			partPUTs++
		}
	}
	if got.exit != int(result.ExitCheckFailed) || partPUTs != 3 || strings.Contains(got.stdout, "uploads.example.test") || !strings.Contains(got.stdout, string(result.DiagAPIHTTPError)) {
		t.Fatalf("puts %d exit %d stdout %s", partPUTs, got.exit, got.stdout)
	}
	root = writeVideo(t)
	image := &studioFake{putStatus: 403}
	// An image uses one PUT. Reuse the video fixture's png thumbnail as a screenshot instead.
	shot := filepath.Join(root, "press", "shot.png")
	if err := os.WriteFile(shot, []byte(pngFile), 0o644); err != nil {
		t.Fatal(err)
	}
	got = runAt(root, []string{"studio", "media", "upload", "--kind", "screenshot", "--yes", "--base-url", studioBaseURL, "--json", "press/shot.png"}, studioEnv(), image)
	puts := 0
	for _, hit := range image.hits {
		if hit.Method == http.MethodPut {
			puts++
		}
	}
	if got.exit != int(result.ExitCheckFailed) || puts != 1 || !strings.Contains(got.stdout, "PUT returned 403") {
		t.Fatalf("puts %d exit %d stdout %s", puts, got.exit, got.stdout)
	}
}

func TestVideoOversizeIsRefusedBeforeRequest(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "big.mp4")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(studio.VideoMaxBytes() + 1); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	got := runAt(root, []string{"studio", "media", "upload", "--kind", "video", "--thumbnail", "thumb.png", "--yes", "--base-url", studioBaseURL, "--json", "big.mp4"}, studioEnv(), refuseNet{})
	if got.exit != int(result.ExitUsage) || !strings.Contains(got.stdout, string(result.DiagStudioMediaFileInvalid)) || !strings.Contains(got.stdout, "375000000") {
		t.Fatalf("exit %d stdout %s", got.exit, got.stdout)
	}
}

func TestStudioRequestsMatchUploadDescription(t *testing.T) {
	f := &studioFake{wide: true}
	steps := []invocation{
		{args: []string{"studio", "whoami", "--base-url", studioBaseURL, "--json"}, http: f, env: studioEnv()},
		{args: []string{"studio", "game", "create", "--name", "Star Drift", "--base-url", studioBaseURL, "--yes", "--json"}, http: f, env: studioEnv()},
		{args: []string{"studio", "game", "import-steam", "--steam-id", "1234560", "--out", "imported.toml", "--base-url", studioBaseURL, "--yes", "--json"}, http: f, env: studioEnv()},
	}
	for _, in := range steps {
		got := in.run(t)
		if got.exit != 0 {
			t.Fatalf("exit %d stdout %s", got.exit, got.stdout)
		}
	}
	bound := &studioFake{}
	files := fixture{"game.toml": updateGameFile, "press/shot.png": pngFile}
	more := []invocation{
		{args: []string{"studio", "game", "update", "--file", "game.toml", "--base-url", studioBaseURL, "--yes", "--json"}, files: files, http: bound, env: studioEnv()},
		{args: []string{"studio", "game", "set", "short-description", "--value", "A roguelike in orbit.", "--base-url", studioBaseURL, "--yes", "--json"}, http: bound, env: studioEnv()},
		{args: []string{"studio", "game", "requirements", "set", "--platform", "windows", "--level", "minimum", "--os", "Windows 10", "--base-url", studioBaseURL, "--yes", "--json"}, http: bound, env: studioEnv()},
		{args: []string{"studio", "media", "list", "--base-url", studioBaseURL, "--json"}, http: bound, env: studioEnv()},
		{args: []string{"studio", "media", "upload", "--kind", "screenshot", "--yes", "--base-url", studioBaseURL, "--json", "press/shot.png"}, files: files, http: bound, env: studioEnv()},
		{args: []string{"studio", "media", "remove", "--yes", "--base-url", studioBaseURL, "--json", removeMediaID}, http: bound, env: studioEnv()},
	}
	for _, in := range more {
		got := in.run(t)
		if got.exit != 0 && !strings.Contains(got.stdout, `"code": "api-error"`) && !strings.Contains(got.stdout, `"ok": true`) {
			t.Fatalf("exit %d stdout %s", got.exit, got.stdout)
		}
	}
	seen := map[string]bool{}
	for _, api := range []*studioFake{f, bound} {
		for _, hit := range api.hits {
			if !strings.HasPrefix(hit.Path, "/v0/") {
				continue
			}
			path := strings.TrimPrefix(hit.Path, "/v0")
			q, err := url.ParseQuery(hit.RawQuery)
			if err != nil {
				t.Fatal(err)
			}
			if err := studio.ValidateRequest(hit.Method, path, q, []byte(hit.Body)); err != nil {
				t.Fatalf("%s %s: %v\n%s", hit.Method, path, err, hit.Body)
			}
			seen[hit.Method+" "+path] = true
		}
	}
	for _, want := range []string{
		"GET /studios/keys/self",
		"GET /studios/apps/steam/import",
		"POST /studios/" + studioID + "/apps",
		"GET /apps/tags",
		"POST /studios/" + studioID + "/apps/" + appID + "/media",
		"POST /studios/" + studioID + "/apps/" + appID + "/media/complete",
		"DELETE /studios/" + studioID + "/apps/" + appID + "/media",
	} {
		if !seen[want] {
			t.Errorf("missing %s in %#v", want, seen)
		}
	}
}

func TestStudioCancelStopsRequest(t *testing.T) {
	started := make(chan struct{})
	rt := &cancelRT{started: started}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan ran, 1)
	go func() {
		var stdout, stderr bytes.Buffer
		exit := Run(ctx, Env{
			Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &stderr,
			Getenv: func(k string) string { return studioEnv()[k] },
			Cwd:    t.TempDir(), Version: testVersion, GOOS: "linux", GOARCH: "amd64", HTTP: rt,
		}, []string{"studio", "whoami", "--base-url", studioBaseURL, "--json"})
		done <- ran{exit: exit, stdout: stdout.String(), stderr: stderr.String()}
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("request did not start")
	}
	cancel()
	select {
	case got := <-done:
		if got.exit != int(result.ExitEnvironment) || strings.Contains(got.stdout, studioTestKey) || !strings.Contains(got.stdout, string(result.DiagAPIUnreachable)) {
			t.Fatalf("exit %d stdout %s", got.exit, got.stdout)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("command did not return after cancel")
	}
}

type cancelRT struct{ started chan struct{} }

func (c *cancelRT) RoundTrip(r *http.Request) (*http.Response, error) {
	select {
	case <-c.started:
	default:
		close(c.started)
	}
	<-r.Context().Done()
	return nil, r.Context().Err()
}

func writeVideo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "press"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "press", "clip.mp4"), []byte(mp4File), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "press", "thumb.png"), []byte(pngFile), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func videoArgs() []string {
	return []string{"studio", "media", "upload", "--kind", "video", "--thumbnail", "press/thumb.png", "--yes", "--base-url", studioBaseURL, "--json", "press/clip.mp4"}
}

func TestWhoamiNullGameMatchesSchema(t *testing.T) {
	got := invocation{
		args: []string{"studio", "whoami", "--base-url", studioBaseURL, "--json"},
		http: &studioFake{wide: true, denyWrites: true}, env: studioEnv(),
	}.run(t)
	if got.exit != 0 || !strings.Contains(got.stdout, `"game": null`) {
		t.Fatalf("exit %d stdout %s", got.exit, got.stdout)
	}
	inst, err := sjs.UnmarshalJSON(strings.NewReader(got.stdout))
	if err != nil {
		t.Fatal(err)
	}
	data := inst.(map[string]any)["data"]
	if err := compile(t, "studio whoami").Validate(data); err != nil {
		t.Fatal(err)
	}
}
