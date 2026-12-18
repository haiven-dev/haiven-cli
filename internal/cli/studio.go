package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"github.com/haiven-dev/haiven-cli/internal/result"
	"github.com/haiven-dev/haiven-cli/internal/studio"
)

// StudioKeyEnv is the studio key. Studio commands read this variable and do
// not read HAIVEN_TOKEN.
const StudioKeyEnv = "HAIVEN_STUDIO_KEY"

const (
	permManageApp = "studio.manage_app"
	permEditApp   = "app.edit"
	selfPath      = "/studios/keys/self"
	catalogPath   = "/apps/tags"
)

type gameMode int

const (
	gameNone gameMode = iota
	gameCreate
	gameRequired
)

type repeatStrings []string

func (r *repeatStrings) String() string { return strings.Join(*r, ",") }

func (r *repeatStrings) Set(v string) error {
	*r = append(*r, v)
	return nil
}

type keySelf struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Prefix string `json:"prefix"`
	Studio struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"studio"`
	App *struct {
		ID       string `json:"id"`
		PublicID int64  `json:"publicId"`
		Name     string `json:"name"`
	} `json:"app"`
	Permissions []string `json:"permissions"`
	ExpiresAt   string   `json:"expiresAt"`
}

func (k keySelf) allows(perm string) bool {
	for _, p := range k.Permissions {
		if p == perm {
			return true
		}
	}
	return false
}

type studioRun struct {
	c        *call
	base     string
	key      string
	client   *studio.Client
	self     keySelf
	gameID   string
	apply    bool
	stopped  bool
	status   int
	code     string
	requests []studioRequest
}

func init() {
	commands = append(commands,
		&command{
			name: "studio whoami", network: true,
			usage:   "haiven studio whoami [--base-url url]",
			summary: "Show the studio, game and permissions of HAIVEN_STUDIO_KEY.",
			inputs:  inputSchema(map[string]any{"base-url": strProp("API base URL. Defaults to HAIVEN_API_URL.")}),
			data:    studioWhoamiData{}, run: runStudioWhoami,
		},
		&command{
			name: "studio game create", network: true, writes: true,
			usage:   "haiven studio game create --name text [--base-url url] [--preview] [--yes]",
			summary: "Create a draft game. A second run creates another draft.",
			inputs: inputSchema(map[string]any{
				"name":     strProp("draft game name"),
				"base-url": strProp("API base URL. Defaults to HAIVEN_API_URL."),
				"preview":  boolProp("plan the request without sending it"),
				"yes":      boolProp("send the request"),
			}, "name"),
			data: studioCreateData{}, run: runStudioGameCreate,
		},
		&command{
			name: "studio game import-steam", network: true, writes: true,
			usage:   "haiven studio game import-steam --steam-id id --out file [--base-url url] [--preview] [--yes]",
			summary: "Write a game file from Steam store text. Refuses to overwrite.",
			inputs: inputSchema(map[string]any{
				"steam-id": strProp("Steam app id"),
				"out":      strProp("game file to write"),
				"base-url": strProp("API base URL. Defaults to HAIVEN_API_URL."),
				"preview":  boolProp("print the file without writing it"),
				"yes":      boolProp("write the file"),
			}, "steam-id", "out"),
			data: studioImportData{}, run: runStudioImportSteam,
		},
		&command{
			name: "studio game update", network: true, writes: true, destructive: true,
			usage:   "haiven studio game update --file file [--game uuid] [--base-url url] [--preview] [--yes]",
			summary: "Make the game page match the file. Tags and links missing from the file are removed.",
			inputs: inputSchema(map[string]any{
				"file":     strProp("game file"),
				"game":     strProp("app UUID, when the key is not bound to a game"),
				"base-url": strProp("API base URL. Defaults to HAIVEN_API_URL."),
				"preview":  boolProp("plan the requests without sending them"),
				"yes":      boolProp("send the requests"),
			}, "file"),
			data: studioUpdateData{}, run: runStudioGameUpdate,
		},
		&command{
			name: "studio game set", network: true, writes: true,
			usage:   "haiven studio game set <name|publishers|short-description|long-description> (--value text... | --from-file path|-) [--game uuid] [--base-url url] [--preview] [--yes]",
			summary: "Change one text field on the game.",
			inputs: inputSchema(map[string]any{
				"field":     positional(0, strProp("name, publishers, short-description or long-description")),
				"value":     strList("field value; repeat for each publisher"),
				"from-file": strProp("read the value from a file, or - for stdin"),
				"game":      strProp("app UUID, when the key is not bound to a game"),
				"base-url":  strProp("API base URL. Defaults to HAIVEN_API_URL."),
				"preview":   boolProp("plan the request without sending it"),
				"yes":       boolProp("send the request"),
			}, "field"),
			data: studioSetData{}, run: runStudioGameSet,
		},
		&command{
			name: "studio game requirements set", network: true, writes: true,
			usage:   "haiven studio game requirements set --platform code --level minimum|recommended [--os text] [--processor text] [--memory text] [--graphics text] [--storage text] [--notes text] [--game uuid] [--base-url url] [--preview] [--yes]",
			summary: "Create or update one requirement row. Other rows are kept.",
			inputs: inputSchema(map[string]any{
				"platform":  strProp("os code, for example windows"),
				"level":     strProp("minimum or recommended"),
				"os":        strProp("operating system text"),
				"processor": strProp("processor text"),
				"memory":    strProp("memory text"),
				"graphics":  strProp("graphics text"),
				"storage":   strProp("storage text"),
				"notes":     strProp("notes"),
				"game":      strProp("app UUID, when the key is not bound to a game"),
				"base-url":  strProp("API base URL. Defaults to HAIVEN_API_URL."),
				"preview":   boolProp("plan the request without sending it"),
				"yes":       boolProp("send the request"),
			}, "platform", "level"),
			data: studioRequirementsData{}, run: runStudioRequirementsSet,
		},
		&command{
			name: "studio media list", network: true,
			usage:   "haiven studio media list [--game uuid] [--base-url url]",
			summary: "List the game's store art, screenshots and videos.",
			inputs: inputSchema(map[string]any{
				"game":     strProp("app UUID, when the key is not bound to a game"),
				"base-url": strProp("API base URL. Defaults to HAIVEN_API_URL."),
			}),
			data: studioMediaListData{}, run: runStudioMediaList,
		},
		&command{
			name: "studio media upload", network: true, writes: true,
			usage:   "haiven studio media upload --kind banner|square|landscape|portrait|screenshot|video <file>... [--thumbnail file] [--title text] [--display-order n] [--source name] [--source-ref ref] [--consent-record ref] [--provenance-file file] [--game uuid] [--base-url url] [--preview] [--yes]",
			summary: "Upload images or one video. A file already listed for this game and kind is skipped.",
			inputs: inputSchema(map[string]any{
				"kind":            strProp("banner, square, landscape, portrait, screenshot or video"),
				"file":            positional(0, strList("files to upload")),
				"thumbnail":       strProp("thumbnail image for a video"),
				"title":           strProp("video title"),
				"display-order":   intProp("first display order for screenshots or video"),
				"source":          strProp("provenance source, default developer_disk"),
				"source-ref":      strProp("provenance source reference"),
				"consent-record":  strProp("provenance consent record"),
				"provenance-file": strProp("JSON Lines file, default provenance.jsonl"),
				"game":            strProp("app UUID, when the key is not bound to a game"),
				"base-url":        strProp("API base URL. Defaults to HAIVEN_API_URL."),
				"preview":         boolProp("plan the requests without sending them"),
				"yes":             boolProp("send the requests"),
			}, "kind", "file"),
			data: studioMediaUploadData{}, run: runStudioMediaUpload,
		},
		&command{
			name: "studio media remove", network: true, writes: true, destructive: true,
			usage:   "haiven studio media remove <media-id>... [--game uuid] [--base-url url] [--preview] [--yes]",
			summary: "Remove media from the game.",
			inputs: inputSchema(map[string]any{
				"media-id": positional(0, strList("media ids")),
				"game":     strProp("app UUID, when the key is not bound to a game"),
				"base-url": strProp("API base URL. Defaults to HAIVEN_API_URL."),
				"preview":  boolProp("plan the request without sending it"),
				"yes":      boolProp("send the request"),
			}, "media-id"),
			data: studioMediaRemoveData{}, run: runStudioMediaRemove,
		},
	)
	commands = append(commands, studioPageCommands()...)
	groups = append(groups, group{
		name:    "studio",
		summary: "Create and update a Studio game, and upload its images and video, with a studio key.",
	})
	fillCommandEffects()
}

func runStudioWhoami(c *call) {
	fs := c.flags()
	baseFlag := fs.String("base-url", "", "API base URL (default: $"+APIURLEnv+")")
	if _, ok := c.parse(fs, 0, 0); !ok {
		return
	}
	s, ok := c.openStudio(*baseFlag)
	if !ok {
		return
	}
	if !s.connect("", "", gameNone) {
		return
	}
	d := s.whoamiData()
	c.out.Data = d
	c.human = func(w io.Writer) {
		fmt.Fprintf(w, "studio: %s (%s)\n", d.Studio.Name, d.Studio.ID)
		if d.Game == nil {
			fmt.Fprintln(w, "game: none")
		} else {
			fmt.Fprintf(w, "game: %s (%s)\n", d.Game.Name, d.Game.ID)
		}
		fmt.Fprintf(w, "prefix: %s\nexpires: %s\n", d.KeyPrefix, d.ExpiresAt)
	}
}

func (c *call) openStudio(baseFlag string) (*studioRun, bool) {
	return c.openStudioClient(baseFlag, true)
}

func (c *call) openStudioClient(baseFlag string, needsKey bool) (*studioRun, bool) {
	base, code, msg := studioBase(baseFlag, c.e.Getenv(APIURLEnv))
	if code != "" {
		if code != result.DiagInvalidFlag {
			c.out.Data = studioErrorData{Contract: studio.Contract()}
		}
		c.out.Fail(code, "%s", msg)
		return nil, false
	}
	key := ""
	if needsKey {
		key = c.e.Getenv(StudioKeyEnv)
		if !strings.HasPrefix(key, "haiven_sk_") {
			c.out.Data = studioErrorData{Contract: studio.Contract()}
			c.out.Fail(result.DiagStudioKeyMissing, "HAIVEN_STUDIO_KEY is unset or is not a studio key")
			return nil, false
		}
	}
	return &studioRun{
		c: c, base: base, key: key, apply: true,
		client: &studio.Client{Base: base, Key: key, UserAgent: "haiven-cli/" + c.e.Version, Transport: c.e.HTTP},
	}, true
}

func (s *studioRun) confirm(preview, yes bool) bool {
	if preview {
		s.apply = false
		return true
	}
	if yes {
		s.apply = true
		return true
	}
	s.c.out.Data = studioErrorData{Contract: studio.Contract()}
	s.c.out.Fail(result.DiagStudioConfirmationRequired, "review --preview before sending, then pass --yes")
	return false
}

func (s *studioRun) connect(perm, game string, mode gameMode) bool {
	if !s.get(selfPath, nil, &s.self) {
		return false
	}
	if s.self.Studio.ID == "" || s.self.ID == "" {
		s.assignError()
		s.c.out.Fail(result.DiagInternalError, "GET %s did not return a key and a studio", selfPath)
		return false
	}
	if perm != "" && !s.self.allows(perm) {
		s.c.out.Data = studioErrorData{Contract: studio.Contract()}
		s.c.out.Fail(result.DiagStudioForbidden, "the key does not have %s", perm)
		return false
	}
	switch mode {
	case gameCreate:
		if s.self.App != nil {
			s.c.out.Data = studioErrorData{Contract: studio.Contract()}
			s.c.out.Fail(result.DiagStudioForbidden, "a key bound to a game cannot create a game")
			return false
		}
	case gameRequired:
		id, ok := s.resolveGame(game)
		if !ok {
			return false
		}
		s.gameID = id
	}
	return true
}

func (s *studioRun) resolveGame(flag string) (string, bool) {
	bound := ""
	if s.self.App != nil {
		bound = s.self.App.ID
	}
	if flag != "" && !uuidOK(flag) {
		s.c.out.Fail(result.DiagInvalidFlag, "game must be a UUID")
		return "", false
	}
	if bound != "" && flag != "" && !strings.EqualFold(bound, flag) {
		s.c.out.Data = studioErrorData{Contract: studio.Contract()}
		s.c.out.Fail(result.DiagStudioForbidden, "the key is bound to a different game")
		return "", false
	}
	if bound != "" {
		return bound, true
	}
	if flag == "" {
		s.c.out.Data = studioErrorData{Contract: studio.Contract()}
		s.c.out.Fail(result.DiagStudioGameRequired, "pass --game with the app UUID, or use a key bound to the game")
		return "", false
	}
	return flag, true
}

func (s *studioRun) whoamiData() studioWhoamiData {
	perms := s.self.Permissions
	if perms == nil {
		perms = []string{}
	}
	d := studioWhoamiData{
		KeyID: s.self.ID, KeyPrefix: s.self.Prefix,
		Studio:      studioParty{ID: s.self.Studio.ID, Name: s.self.Studio.Name},
		Permissions: perms, ExpiresAt: s.self.ExpiresAt, BaseURL: s.base,
		Contract: studio.Contract(),
	}
	if s.self.App != nil {
		d.Game = &studioGame{ID: s.self.App.ID, PublicID: s.self.App.PublicID, Name: s.self.App.Name}
	}
	return d
}

func (s *studioRun) appPath(suffix string) string {
	return "/studios/" + s.self.Studio.ID + "/apps/" + s.gameID + suffix
}

func (s *studioRun) get(path string, query url.Values, dest any) bool {
	return s.getAuth(path, query, dest, true)
}

func (s *studioRun) getPublic(path string, dest any) bool {
	return s.getAuth(path, nil, dest, false)
}

func (s *studioRun) getAuth(path string, query url.Values, dest any, auth bool) bool {
	client := s.client
	if !auth {
		bare := *s.client
		bare.Key = ""
		client = &bare
	}
	resp, err := client.Do(s.c.ctx, http.MethodGet, path, query, nil)
	if err != nil {
		s.failTransport(http.MethodGet, path, err)
		return false
	}
	if resp.Status >= 400 {
		s.noteStatus(http.MethodGet, path, resp)
		return false
	}
	if dest != nil && len(resp.Body) > 0 {
		if err := json.Unmarshal(resp.Body, dest); err != nil {
			s.assignError()
			s.c.out.Fail(result.DiagInternalError, "reading GET %s: %v", path, err)
			s.stopped = true
			return false
		}
	}
	return true
}

// send records a write. In preview it does not call the API and resp is nil.
// keep lists HTTP statuses that stay with the caller instead of stopping the
// command. 202, 422 and 409 from media complete are the kept statuses.
func (s *studioRun) send(method, path string, body, before any) (*studio.Response, bool) {
	return s.sendKeep(method, path, body, before, nil)
}

func (s *studioRun) sendKeep(method, path string, body, before any, keep []int) (*studio.Response, bool) {
	raw, beforeRaw, err := packJSON(body, before)
	if err != nil {
		s.assignError()
		s.c.out.Fail(result.DiagInternalError, "encoding %s %s: %v", method, path, err)
		s.stopped = true
		return nil, false
	}
	if !s.apply {
		s.requests = append(s.requests, studioRequest{Method: method, Path: path, Body: raw, Before: beforeRaw})
		return nil, true
	}
	resp, err := s.client.Do(s.c.ctx, method, path, nil, raw)
	if err != nil {
		s.failTransport(method, path, err)
		return nil, false
	}
	s.requests = append(s.requests, studioRequest{Method: method, Path: path, Body: raw, Before: beforeRaw, Status: resp.Status})
	if resp.Status >= 400 && !slices.Contains(keep, resp.Status) {
		s.noteStatus(method, path, resp)
		return resp, false
	}
	return resp, true
}

func (s *studioRun) finish(data any) {
	s.notePreview()
	s.c.out.Data = data
	reqs := append([]studioRequest(nil), s.requests...)
	s.c.human = func(w io.Writer) {
		for _, r := range reqs {
			fmt.Fprintf(w, "%s %s\n", r.Method, r.Path)
		}
	}
}

func (s *studioRun) writeHeader(applied bool) studioWrite {
	reqs := s.requests
	if reqs == nil {
		reqs = []studioRequest{}
	}
	return studioWrite{
		GameID: s.gameID, Applied: applied, Requests: reqs,
		Contract: studio.Contract(), Response: s.httpResponse(),
	}
}

func (s *studioRun) applied() bool {
	if !s.apply || s.stopped {
		return false
	}
	for _, r := range s.requests {
		if r.Status >= 200 && r.Status < 300 {
			return true
		}
	}
	return false
}

func (s *studioRun) notePreview() {
	if !s.apply && !s.stopped && len(s.requests) > 0 {
		s.c.out.Next = []string{"Repeat with --yes to send these requests."}
	}
}

func (s *studioRun) failTransport(method, path string, err error) {
	s.stopped = true
	msg := fmt.Sprintf("%s %s: %v", method, path, err)
	if text := s.answered(); text != "" {
		msg += "; answered " + text
	}
	s.assignError()
	s.c.out.Fail(result.DiagAPIUnreachable, "%s", redactKey(msg, s.key))
}

func (s *studioRun) noteStatus(method, path string, resp *studio.Response) {
	s.stopped = true
	s.status = resp.Status
	s.code = apiCode(resp.Body)
	diag := result.DiagAPIHTTPError
	switch resp.Status {
	case http.StatusUnauthorized:
		diag = result.DiagStudioKeyRefused
	case http.StatusForbidden:
		diag = result.DiagStudioForbidden
	}
	msg := fmt.Sprintf("HTTP %d from %s %s", resp.Status, method, path)
	if s.code != "" {
		msg += ": " + s.code
	}
	if text := s.answered(); text != "" && method != http.MethodGet {
		msg += "; answered " + text
	}
	s.assignError()
	s.c.out.Fail(diag, "%s", redactKey(msg, s.key))
}

func (s *studioRun) assignError() {
	d := studioErrorData{Contract: studio.Contract(), GameID: s.gameID, Response: s.httpResponse()}
	if len(s.requests) > 0 {
		d.Requests = s.requests
	}
	s.c.out.Data = d
}

func (s *studioRun) httpResponse() *studioResponse {
	if s.status == 0 {
		return nil
	}
	return &studioResponse{Status: s.status, Code: s.code}
}

func (s *studioRun) answered() string {
	parts := make([]string, 0, len(s.requests))
	for _, r := range s.requests {
		if r.Status == 0 {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s %s -> %d", r.Method, r.Path, r.Status))
	}
	return strings.Join(parts, ", ")
}

func (c *call) absPath(path string) string {
	if path == "" || path == "-" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(c.e.Cwd, path)
}

func packJSON(body, before any) (json.RawMessage, json.RawMessage, error) {
	raw, err := studio.Marshal(body)
	if err != nil {
		return nil, nil, err
	}
	if before == nil {
		return raw, nil, nil
	}
	prev, err := studio.Marshal(before)
	if err != nil {
		return nil, nil, err
	}
	return raw, prev, nil
}

func apiCode(body []byte) string {
	var doc struct {
		Code string `json:"code"`
	}
	if len(body) == 0 || json.Unmarshal(body, &doc) != nil {
		return ""
	}
	return doc.Code
}

func redactKey(text, key string) string {
	if key == "" {
		return text
	}
	return strings.ReplaceAll(text, key, "[redacted]")
}

func uuidOK(v string) bool {
	if len(v) != 36 {
		return false
	}
	for i, r := range v {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
				return false
			}
		}
	}
	return true
}

func studioBase(flagValue, envValue string) (string, result.DiagnosticCode, string) {
	raw := strings.TrimSpace(flagValue)
	if raw == "" {
		raw = strings.TrimSpace(envValue)
	}
	if raw == "" {
		return "", result.DiagStudioTargetMissing, "neither --base-url nor " + APIURLEnv + " is set"
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.Opaque != "" {
		return "", result.DiagInvalidFlag, "base URL must be https, or http://localhost or http://127.0.0.1"
	}
	if u.User != nil {
		return "", result.DiagInvalidFlag, "base URL must not include user info"
	}
	host := strings.ToLower(u.Hostname())
	if u.Scheme == "http" && host != "localhost" && host != "127.0.0.1" {
		return "", result.DiagStudioTargetInsecure, "the base URL is plain HTTP and not local"
	}
	u.Fragment = ""
	u.RawQuery = ""
	return strings.TrimRight(u.String(), "/"), "", ""
}

func decodeBody(resp *studio.Response, dest any) error {
	if dest == nil || resp == nil || len(resp.Body) == 0 {
		return nil
	}
	if err := json.Unmarshal(resp.Body, dest); err != nil {
		return err
	}
	return nil
}

func sameStrings(a, b []string) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func slashPath(path string) string {
	return strings.ReplaceAll(path, `\`, "/")
}

func strPtr(v string) *string { return &v }
