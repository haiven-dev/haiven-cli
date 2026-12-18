package cli

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/haiven-dev/haiven-cli/internal/result"
	"github.com/haiven-dev/haiven-cli/internal/studio"
)

const previewNext = "Repeat with --yes to send these requests."

const keptRequirementsNote = "Requirement rows not in the file are kept. No route deletes them."

func runStudioGameCreate(c *call) {
	fs := c.flags()
	name := fs.String("name", "", "draft game name")
	baseFlag := fs.String("base-url", "", "API base URL")
	preview := fs.Bool("preview", false, "plan the request without sending it")
	yes := fs.Bool("yes", false, "send the request")
	if _, ok := c.parse(fs, 0, 0); !ok {
		return
	}
	if strings.TrimSpace(*name) == "" {
		c.out.Fail(result.DiagInvalidFlag, "name is required")
		return
	}
	s, ok := c.openStudio(*baseFlag)
	if !ok {
		return
	}
	if !s.confirm(*preview, *yes) || !s.connect(permManageApp, "", gameCreate) {
		return
	}
	body := struct {
		Name string `json:"name"`
	}{Name: *name}
	resp, ok := s.send(http.MethodPost, "/studios/"+s.self.Studio.ID+"/apps", body, nil)
	if !ok {
		return
	}
	if s.apply {
		var created struct {
			ID string `json:"id"`
		}
		if err := decodeBody(resp, &created); err != nil || created.ID == "" {
			s.assignError()
			s.c.out.Fail(result.DiagInternalError, "POST /studios/%s/apps did not return a game id", s.self.Studio.ID)
			return
		}
		s.gameID = created.ID
	}
	s.finish(studioCreateData{studioWrite: s.writeHeader(s.applied())})
}

func runStudioImportSteam(c *call) {
	fs := c.flags()
	steamID := fs.String("steam-id", "", "Steam app id")
	out := fs.String("out", "", "game file to write")
	baseFlag := fs.String("base-url", "", "API base URL")
	preview := fs.Bool("preview", false, "print the file without writing it")
	yes := fs.Bool("yes", false, "write the file")
	if _, ok := c.parse(fs, 0, 0); !ok {
		return
	}
	id, ok := c.steamAppID(*steamID)
	if !ok {
		return
	}
	if strings.TrimSpace(*out) == "" {
		c.out.Fail(result.DiagInvalidFlag, "out is required")
		return
	}
	s, ok := c.openStudio(*baseFlag)
	if !ok {
		return
	}
	if !s.confirm(*preview, *yes) {
		return
	}
	abs := c.absPath(*out)
	if s.apply {
		if _, err := os.Stat(abs); err == nil {
			c.out.Data = studioErrorData{Contract: studio.Contract()}
			c.out.Add(result.Diagnostic{
				Code:     result.DiagStudioGameFileInvalid,
				Severity: result.SeverityError,
				Message:  *out + " already exists",
				Fix:      "Choose a path that does not exist.",
			})
			return
		} else if !os.IsNotExist(err) {
			c.out.Data = studioErrorData{Contract: studio.Contract()}
			c.out.Fail(result.DiagStudioGameFileInvalid, "checking %s: %v", *out, err)
			return
		}
	}
	if !s.connect("", "", gameNone) {
		return
	}
	var imported steamImport
	if !s.get(steamImportPath, url.Values{"steamID": {id}}, &imported) {
		return
	}
	text := renderSteamTOML(id, imported)
	applied := false
	if s.apply {
		f, err := os.OpenFile(abs, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			s.assignError()
			if os.IsExist(err) {
				s.c.out.Add(result.Diagnostic{
					Code:     result.DiagStudioGameFileInvalid,
					Severity: result.SeverityError,
					Message:  *out + " already exists",
					Fix:      "Choose a path that does not exist.",
				})
				return
			}
			s.c.out.Fail(result.DiagStudioGameFileInvalid, "writing %s: %v", *out, err)
			return
		}
		_, werr := io.WriteString(f, text)
		cerr := f.Close()
		if werr != nil || cerr != nil {
			s.assignError()
			s.c.out.Fail(result.DiagStudioGameFileInvalid, "writing %s: %v", *out, firstErr(werr, cerr))
			return
		}
		applied = true
	}
	if !s.apply {
		s.c.out.Next = []string{previewNext}
	}
	s.finish(studioImportData{
		SteamID: id, Out: slashPath(*out), Applied: applied, File: text,
		Requests: []studioRequest{}, Contract: studio.Contract(),
	})
}

const steamImportPath = "/studios/apps/steam/import"

func (c *call) steamAppID(raw string) (string, bool) {
	id, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || id <= 0 {
		c.out.Fail(result.DiagInvalidFlag, "steam-id must be a positive Steam app id")
		return "", false
	}
	return strconv.Itoa(id), true
}

func firstErr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

type steamImport struct {
	Name             string   `json:"name"`
	Publisher        []string `json:"publisher"`
	ShortDescription string   `json:"shortDescription"`
	LongDescription  string   `json:"longDescription"`
	HeaderImage      string   `json:"headerImage"`
	ScreenShots      []struct {
		PathFull string `json:"path_full"`
	} `json:"screenShots"`
	Videos []struct {
		Thumbnail string `json:"thumbnail"`
		DashAV1   string `json:"dash_av1"`
		DashH264  string `json:"dash_h264"`
		HLSH264   string `json:"hls_h264"`
	} `json:"videos"`
}

func renderSteamTOML(steamID string, in steamImport) string {
	file := studioGameFile{
		Schema:           studioGameSchemaID,
		GameID:           "",
		Name:             in.Name,
		Publishers:       in.Publisher,
		ShortDescription: in.ShortDescription,
		LongDescription:  in.LongDescription,
		Source: &studioGameSource{
			Kind: "steam_store",
			Ref:  "https://store.steampowered.com/app/" + steamID,
		},
	}
	if file.Publishers == nil {
		file.Publishers = []string{}
	}
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(file); err != nil {
		return "schema = \"" + studioGameSchemaID + "\"\ngame_id = \"\"\n"
	}
	text := buf.String()
	if !strings.Contains(text, "game_id") {
		lines := strings.Split(text, "\n")
		var rebuilt []string
		inserted := false
		for _, line := range lines {
			rebuilt = append(rebuilt, line)
			if !inserted && strings.HasPrefix(line, "schema ") {
				rebuilt = append(rebuilt, `game_id = ""`)
				inserted = true
			}
		}
		text = strings.Join(rebuilt, "\n")
	}
	var comments []string
	if in.HeaderImage != "" {
		comments = append(comments, "header: "+in.HeaderImage)
	}
	for _, shot := range in.ScreenShots {
		if shot.PathFull != "" {
			comments = append(comments, "screenshot: "+shot.PathFull)
		}
	}
	for _, video := range in.Videos {
		if video.Thumbnail != "" {
			comments = append(comments, "video thumbnail: "+video.Thumbnail)
		}
		if video.HLSH264 != "" {
			comments = append(comments, "video hls: "+video.HLSH264)
		}
		if video.DashH264 != "" {
			comments = append(comments, "video dash: "+video.DashH264)
		}
		if video.DashAV1 != "" {
			comments = append(comments, "video dash av1: "+video.DashAV1)
		}
	}
	if len(comments) == 0 {
		if !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		return text
	}
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	text += "\n# Steam media. These URLs are not downloaded.\n"
	for _, line := range comments {
		text += "# " + line + "\n"
	}
	return text
}

func runStudioGameUpdate(c *call) {
	fs := c.flags()
	fileFlag := fs.String("file", "", "game file")
	gameFlag := fs.String("game", "", "app UUID")
	baseFlag := fs.String("base-url", "", "API base URL")
	preview := fs.Bool("preview", false, "plan the requests without sending them")
	yes := fs.Bool("yes", false, "send the requests")
	if _, ok := c.parse(fs, 0, 0); !ok {
		return
	}
	if strings.TrimSpace(*fileFlag) == "" {
		c.out.Fail(result.DiagInvalidFlag, "file is required")
		return
	}
	if *gameFlag != "" && !uuidOK(*gameFlag) {
		c.out.Fail(result.DiagInvalidFlag, "game must be a UUID")
		return
	}
	doc, err := readGameFile(c.absPath(*fileFlag))
	if err != nil {
		c.out.Data = studioErrorData{Contract: studio.Contract()}
		c.out.Fail(result.DiagStudioGameFileInvalid, "%s", err.Error())
		return
	}
	if doc.file.GameID != "" {
		if !uuidOK(doc.file.GameID) {
			c.out.Data = studioErrorData{Contract: studio.Contract()}
			c.out.Fail(result.DiagStudioGameFileInvalid, "game_id must be a UUID")
			return
		}
		if *gameFlag != "" && !strings.EqualFold(*gameFlag, doc.file.GameID) {
			c.out.Data = studioErrorData{Contract: studio.Contract()}
			c.out.Fail(result.DiagStudioGameFileInvalid, "game_id does not match --game")
			return
		}
	}
	game := *gameFlag
	if game == "" {
		game = doc.file.GameID
	}
	s, ok := c.openStudio(*baseFlag)
	if !ok {
		return
	}
	if !s.confirm(*preview, *yes) || !s.connect(permEditApp, game, gameRequired) {
		return
	}
	var remote remoteApp
	if !s.get(s.appPath(""), nil, &remote) {
		return
	}
	patch, before := appDiff(doc, remote)
	var tagAdds, tagDels []string
	if doc.meta.IsDefined("tags") {
		var catalog, current []tagRow
		if !s.getPublic(catalogPath, &catalog) || !s.get(s.appPath("/tags"), nil, &current) {
			return
		}
		var unknown string
		tagAdds, tagDels, unknown = tagDiff(doc.file.Tags, catalog, current)
		if unknown != "" {
			s.assignError()
			s.c.out.Fail(result.DiagStudioGameFileInvalid, "unknown tag %q", unknown)
			return
		}
	}
	var linkAdds []linkCreate
	var linkPatches []linkPatch
	var linkDels []string
	if doc.meta.IsDefined("links") {
		var current []remoteLink
		if !s.get(s.appPath("/external-links"), nil, &current) {
			return
		}
		linkAdds, linkPatches, linkDels = linkDiff(doc.file.Links, current)
	}
	var reqBody []reqWrite
	var kept []studioKept
	requirementsDefined := doc.meta.IsDefined("requirements")
	if requirementsDefined {
		var current []remoteReq
		if !s.get(s.appPath("/requirements"), nil, &current) {
			return
		}
		reqBody, kept = reqDiff(doc, current)
	}
	if patch != nil {
		if _, ok := s.send(http.MethodPatch, s.appPath(""), patch, before); !ok {
			return
		}
	}
	if len(tagAdds) > 0 {
		if _, ok := s.send(http.MethodPost, s.appPath("/tags"), tagAdds, nil); !ok {
			return
		}
	}
	if len(tagDels) > 0 {
		if _, ok := s.send(http.MethodDelete, s.appPath("/tags"), tagDels, nil); !ok {
			return
		}
	}
	if len(linkAdds) > 0 {
		if _, ok := s.send(http.MethodPost, s.appPath("/external-links"), linkAdds, nil); !ok {
			return
		}
	}
	if len(linkPatches) > 0 {
		if _, ok := s.send(http.MethodPatch, s.appPath("/external-links"), linkPatches, nil); !ok {
			return
		}
	}
	if len(linkDels) > 0 {
		if _, ok := s.send(http.MethodDelete, s.appPath("/external-links"), linkDels, nil); !ok {
			return
		}
	}
	if len(reqBody) > 0 {
		if _, ok := s.send(http.MethodPost, s.appPath("/requirements"), reqBody, nil); !ok {
			return
		}
	}
	data := studioUpdateData{studioWrite: s.writeHeader(s.applied())}
	if requirementsDefined && len(kept) > 0 {
		data.Kept = kept
		data.Note = keptRequirementsNote
	}
	s.finish(data)
}

type gameDocument struct {
	file studioGameFile
	meta toml.MetaData
	raw  map[string]any
}

func readGameFile(abs string) (gameDocument, error) {
	raw, err := os.ReadFile(abs)
	if err != nil {
		return gameDocument{}, err
	}
	var file studioGameFile
	md, err := toml.Decode(string(raw), &file)
	if err != nil {
		return gameDocument{}, err
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		return gameDocument{}, fmt.Errorf("unknown field %s", undecoded[0].String())
	}
	if file.Schema != studioGameSchemaID {
		return gameDocument{}, fmt.Errorf("schema must be %s", studioGameSchemaID)
	}
	var doc map[string]any
	if _, err := toml.Decode(string(raw), &doc); err != nil {
		return gameDocument{}, err
	}
	for i, link := range file.Links {
		if strings.TrimSpace(link.Type) == "" || strings.TrimSpace(link.Link) == "" {
			return gameDocument{}, fmt.Errorf("links[%d] needs type and link", i)
		}
	}
	for i, row := range file.Requirements {
		if strings.TrimSpace(row.Platform) == "" {
			return gameDocument{}, fmt.Errorf("requirements[%d] needs platform", i)
		}
		if row.Level != "minimum" && row.Level != "recommended" {
			return gameDocument{}, fmt.Errorf("requirements[%d] level must be minimum or recommended", i)
		}
	}
	return gameDocument{file: file, meta: md, raw: doc}, nil
}

type remoteApp struct {
	Name             string   `json:"name"`
	Publishers       []string `json:"publishers"`
	ShortDescription string   `json:"shortDescription"`
	LongDescription  string   `json:"longDescription"`
}

type appPatch struct {
	Name             *string   `json:"name,omitempty"`
	Publishers       *[]string `json:"publishers,omitempty"`
	ShortDescription *string   `json:"shortDescription,omitempty"`
	LongDescription  *string   `json:"longDescription,omitempty"`
}

func appDiff(doc gameDocument, remote remoteApp) (patch, before *appPatch) {
	var next, prev appPatch
	changed := false
	if doc.meta.IsDefined("name") && doc.file.Name != remote.Name {
		next.Name = strPtr(doc.file.Name)
		prev.Name = strPtr(remote.Name)
		changed = true
	}
	if doc.meta.IsDefined("publishers") && !sameStrings(nilSlice(doc.file.Publishers), nilSlice(remote.Publishers)) {
		next.Publishers = slicePtr(doc.file.Publishers)
		prev.Publishers = slicePtr(remote.Publishers)
		changed = true
	}
	if doc.meta.IsDefined("short_description") && doc.file.ShortDescription != remote.ShortDescription {
		next.ShortDescription = strPtr(doc.file.ShortDescription)
		prev.ShortDescription = strPtr(remote.ShortDescription)
		changed = true
	}
	if doc.meta.IsDefined("long_description") && doc.file.LongDescription != remote.LongDescription {
		next.LongDescription = strPtr(doc.file.LongDescription)
		prev.LongDescription = strPtr(remote.LongDescription)
		changed = true
	}
	if !changed {
		return nil, nil
	}
	return &next, &prev
}

func nilSlice(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func slicePtr(v []string) *[]string {
	cp := append([]string{}, nilSlice(v)...)
	return &cp
}

type tagRow struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func tagDiff(names []string, catalog, current []tagRow) (add, del []string, unknown string) {
	byName := map[string]string{}
	for _, row := range catalog {
		if _, ok := byName[row.Name]; !ok {
			byName[row.Name] = row.ID
		}
	}
	want := map[string]bool{}
	for _, name := range names {
		id, ok := byName[name]
		if !ok {
			return nil, nil, name
		}
		if !want[id] {
			add = append(add, id)
		}
		want[id] = true
	}
	have := map[string]bool{}
	for _, row := range current {
		have[row.ID] = true
		if !want[row.ID] {
			del = append(del, row.ID)
		}
	}
	var filtered []string
	for _, id := range add {
		if !have[id] {
			filtered = append(filtered, id)
		}
	}
	slices.Sort(filtered)
	slices.Sort(del)
	return filtered, del, ""
}

type remoteLink struct {
	ID    string  `json:"id"`
	Type  string  `json:"linkType"`
	Label *string `json:"label"`
	Link  string  `json:"link"`
}

type linkCreate struct {
	Type  string  `json:"type"`
	Label *string `json:"label,omitempty"`
	Link  string  `json:"link"`
}

type linkPatch struct {
	ID    string  `json:"id"`
	Type  string  `json:"type"`
	Label *string `json:"label,omitempty"`
	Link  string  `json:"link"`
}

func linkDiff(file []studioGameLink, remote []remoteLink) (adds []linkCreate, patches []linkPatch, dels []string) {
	used := make([]bool, len(remote))
	for _, item := range file {
		publicLink := studioPublicLink(item.Link)
		idx := matchLink(item.Type, publicLink, remote, used)
		if idx < 0 {
			adds = append(adds, linkCreate{Type: item.Type, Label: labelPtr(item.Label), Link: item.Link})
			continue
		}
		used[idx] = true
		prev := remote[idx]
		labelChanged := item.Type == "store" && item.Label != deref(prev.Label)
		if publicLink != prev.Link || labelChanged {
			patches = append(patches, linkPatch{ID: prev.ID, Type: item.Type, Label: labelPtr(item.Label), Link: item.Link})
		}
	}
	for i, row := range remote {
		if !used[i] {
			dels = append(dels, row.ID)
		}
	}
	slices.SortFunc(patches, func(a, b linkPatch) int { return strings.Compare(a.ID, b.ID) })
	slices.Sort(dels)
	return adds, patches, dels
}

func matchLink(linkType, publicLink string, remote []remoteLink, used []bool) int {
	for i, row := range remote {
		if !used[i] && row.Type == linkType && (linkType != "store" || row.Link == publicLink) {
			return i
		}
	}
	return -1
}

// studioPublicLink projects the file URL into the form returned by the API.
// Parsing the returned URL again could mistake a decoded path character for a delimiter.
func studioPublicLink(link string) string {
	raw := strings.TrimSpace(link)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return link
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	return "https://" + host + strings.TrimRight(u.Path, "/")
}

func labelPtr(label string) *string {
	if label == "" {
		return nil
	}
	return strPtr(label)
}

type remoteReq struct {
	OSCode        string  `json:"osCode"`
	ReqType       string  `json:"reqType"`
	OSDescription *string `json:"osDescription"`
	Processor     *string `json:"processor"`
	Memory        *string `json:"memory"`
	Graphics      *string `json:"graphics"`
	Storage       *string `json:"storage"`
	Notes         *string `json:"notes"`
}

type reqWrite struct {
	OSCode        string  `json:"osCode"`
	ReqType       string  `json:"reqType"`
	OSDescription *string `json:"osDescription,omitempty"`
	Processor     *string `json:"processor,omitempty"`
	Memory        *string `json:"memory,omitempty"`
	Graphics      *string `json:"graphics,omitempty"`
	Storage       *string `json:"storage,omitempty"`
	Notes         *string `json:"notes,omitempty"`
}

func reqDiff(doc gameDocument, remote []remoteReq) ([]reqWrite, []studioKept) {
	keys := requirementKeys(doc.raw)
	byKey := map[string]remoteReq{}
	for _, row := range remote {
		byKey[row.OSCode+"\x00"+row.ReqType] = row
	}
	want := map[string]bool{}
	var body []reqWrite
	for i, row := range doc.file.Requirements {
		key := row.Platform + "\x00" + row.Level
		want[key] = true
		present := map[string]bool{}
		if i < len(keys) {
			present = keys[i]
		}
		current, exists := byKey[key]
		write := reqFromFile(row, present)
		if !exists || reqChanged(write, current, present) {
			body = append(body, write)
		}
	}
	var kept []studioKept
	for _, row := range remote {
		if !want[row.OSCode+"\x00"+row.ReqType] {
			kept = append(kept, studioKept{Platform: row.OSCode, Level: row.ReqType})
		}
	}
	slices.SortFunc(kept, func(a, b studioKept) int {
		if a.Platform != b.Platform {
			return strings.Compare(a.Platform, b.Platform)
		}
		return strings.Compare(a.Level, b.Level)
	})
	return body, kept
}

func requirementKeys(doc map[string]any) []map[string]bool {
	var rows []map[string]any
	switch raw := doc["requirements"].(type) {
	case []map[string]any:
		rows = raw
	case []any:
		for _, row := range raw {
			obj, _ := row.(map[string]any)
			rows = append(rows, obj)
		}
	}
	out := make([]map[string]bool, len(rows))
	for i, obj := range rows {
		keys := map[string]bool{}
		for name := range obj {
			keys[name] = true
		}
		out[i] = keys
	}
	return out
}

func reqFromFile(row studioGameReq, present map[string]bool) reqWrite {
	write := reqWrite{OSCode: row.Platform, ReqType: row.Level}
	if present["os"] {
		write.OSDescription = strPtr(row.OS)
	}
	if present["processor"] {
		write.Processor = strPtr(row.Processor)
	}
	if present["memory"] {
		write.Memory = strPtr(row.Memory)
	}
	if present["graphics"] {
		write.Graphics = strPtr(row.Graphics)
	}
	if present["storage"] {
		write.Storage = strPtr(row.Storage)
	}
	if present["notes"] {
		write.Notes = strPtr(row.Notes)
	}
	return write
}

func reqChanged(write reqWrite, current remoteReq, present map[string]bool) bool {
	if present["os"] && write.OSDescription != nil && *write.OSDescription != deref(current.OSDescription) {
		return true
	}
	if present["processor"] && write.Processor != nil && *write.Processor != deref(current.Processor) {
		return true
	}
	if present["memory"] && write.Memory != nil && *write.Memory != deref(current.Memory) {
		return true
	}
	if present["graphics"] && write.Graphics != nil && *write.Graphics != deref(current.Graphics) {
		return true
	}
	if present["storage"] && write.Storage != nil && *write.Storage != deref(current.Storage) {
		return true
	}
	if present["notes"] && write.Notes != nil && *write.Notes != deref(current.Notes) {
		return true
	}
	return false
}

func deref(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func runStudioGameSet(c *call) {
	fs := c.flags()
	var values repeatStrings
	fs.Var(&values, "value", "field value; repeat for each publisher")
	fromFile := fs.String("from-file", "", "read the value from a file, or - for stdin")
	gameFlag := fs.String("game", "", "app UUID")
	baseFlag := fs.String("base-url", "", "API base URL")
	preview := fs.Bool("preview", false, "plan the request without sending it")
	yes := fs.Bool("yes", false, "send the request")
	rest, ok := c.parse(fs, 1, 1)
	if !ok {
		return
	}
	field := rest[0]
	jsonName, publishers, ok := setField(field)
	if !ok {
		c.out.Fail(result.DiagInvalidFlag, "field must be name, publishers, short-description or long-description")
		return
	}
	if *gameFlag != "" && !uuidOK(*gameFlag) {
		c.out.Fail(result.DiagInvalidFlag, "game must be a UUID")
		return
	}
	if len(values) > 0 && *fromFile != "" {
		c.out.Fail(result.DiagInvalidFlag, "pass --value or --from-file, not both")
		return
	}
	if len(values) == 0 && *fromFile == "" {
		c.out.Fail(result.DiagInvalidFlag, "pass --value or --from-file")
		return
	}
	if !publishers && len(values) > 1 {
		c.out.Fail(result.DiagInvalidFlag, "--value is repeated only for publishers")
		return
	}
	text := ""
	names := []string(values)
	if *fromFile != "" {
		raw, err := readFrom(c, *fromFile)
		if err != nil {
			c.out.Fail(result.DiagInvalidFlag, "reading %s: %v", *fromFile, err)
			return
		}
		if publishers {
			names = publisherLines(raw)
		} else {
			text = strings.TrimRight(raw, "\r\n")
		}
	} else if !publishers {
		text = values[0]
	}
	s, ok := c.openStudio(*baseFlag)
	if !ok {
		return
	}
	if !s.confirm(*preview, *yes) || !s.connect(permEditApp, *gameFlag, gameRequired) {
		return
	}
	var remote remoteApp
	if !s.get(s.appPath(""), nil, &remote) {
		return
	}
	patch, before, changed := oneFieldPatch(jsonName, publishers, text, names, remote)
	if changed {
		if _, ok := s.send(http.MethodPatch, s.appPath(""), patch, before); !ok {
			return
		}
	}
	s.finish(studioSetData{studioWrite: s.writeHeader(s.applied())})
}

func setField(field string) (jsonName string, publishers, ok bool) {
	switch field {
	case "name":
		return "name", false, true
	case "publishers":
		return "publishers", true, true
	case "short-description":
		return "shortDescription", false, true
	case "long-description":
		return "longDescription", false, true
	default:
		return "", false, false
	}
}

func readFrom(c *call, path string) (string, error) {
	if path == "-" {
		b, err := io.ReadAll(c.e.Stdin)
		return string(b), err
	}
	b, err := os.ReadFile(c.absPath(path))
	return string(b), err
}

func publisherLines(raw string) []string {
	var names []string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(strings.TrimRight(line, "\r"))
		if line != "" {
			names = append(names, line)
		}
	}
	if names == nil {
		names = []string{}
	}
	return names
}

func oneFieldPatch(jsonName string, publishers bool, text string, names []string, remote remoteApp) (patch, before *appPatch, changed bool) {
	var next, prev appPatch
	switch jsonName {
	case "name":
		if text == remote.Name {
			return nil, nil, false
		}
		next.Name = strPtr(text)
		prev.Name = strPtr(remote.Name)
	case "shortDescription":
		if text == remote.ShortDescription {
			return nil, nil, false
		}
		next.ShortDescription = strPtr(text)
		prev.ShortDescription = strPtr(remote.ShortDescription)
	case "longDescription":
		if text == remote.LongDescription {
			return nil, nil, false
		}
		next.LongDescription = strPtr(text)
		prev.LongDescription = strPtr(remote.LongDescription)
	case "publishers":
		if sameStrings(nilSlice(names), nilSlice(remote.Publishers)) {
			return nil, nil, false
		}
		next.Publishers = slicePtr(names)
		prev.Publishers = slicePtr(remote.Publishers)
	}
	return &next, &prev, true
}

func runStudioRequirementsSet(c *call) {
	fs := c.flags()
	platform := fs.String("platform", "", "os code")
	level := fs.String("level", "", "minimum or recommended")
	osText := fs.String("os", "", "operating system text")
	processor := fs.String("processor", "", "processor text")
	memory := fs.String("memory", "", "memory text")
	graphics := fs.String("graphics", "", "graphics text")
	storage := fs.String("storage", "", "storage text")
	notes := fs.String("notes", "", "notes")
	gameFlag := fs.String("game", "", "app UUID")
	baseFlag := fs.String("base-url", "", "API base URL")
	preview := fs.Bool("preview", false, "plan the request without sending it")
	yes := fs.Bool("yes", false, "send the request")
	if _, ok := c.parse(fs, 0, 0); !ok {
		return
	}
	if strings.TrimSpace(*platform) == "" {
		c.out.Fail(result.DiagInvalidFlag, "platform is required")
		return
	}
	if *level != "minimum" && *level != "recommended" {
		c.out.Fail(result.DiagInvalidFlag, "level must be minimum or recommended")
		return
	}
	if *gameFlag != "" && !uuidOK(*gameFlag) {
		c.out.Fail(result.DiagInvalidFlag, "game must be a UUID")
		return
	}
	visited := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { visited[f.Name] = true })
	s, ok := c.openStudio(*baseFlag)
	if !ok {
		return
	}
	if !s.confirm(*preview, *yes) || !s.connect(permEditApp, *gameFlag, gameRequired) {
		return
	}
	var current []remoteReq
	if !s.get(s.appPath("/requirements"), nil, &current) {
		return
	}
	write := reqWrite{OSCode: *platform, ReqType: *level}
	present := map[string]bool{}
	if visited["os"] {
		write.OSDescription = strPtr(*osText)
		present["os"] = true
	}
	if visited["processor"] {
		write.Processor = strPtr(*processor)
		present["processor"] = true
	}
	if visited["memory"] {
		write.Memory = strPtr(*memory)
		present["memory"] = true
	}
	if visited["graphics"] {
		write.Graphics = strPtr(*graphics)
		present["graphics"] = true
	}
	if visited["storage"] {
		write.Storage = strPtr(*storage)
		present["storage"] = true
	}
	if visited["notes"] {
		write.Notes = strPtr(*notes)
		present["notes"] = true
	}
	var found *remoteReq
	for i := range current {
		if current[i].OSCode == *platform && current[i].ReqType == *level {
			found = &current[i]
			break
		}
	}
	send := found == nil || reqChanged(write, *found, present)
	if send {
		if _, ok := s.send(http.MethodPost, s.appPath("/requirements"), []reqWrite{write}, nil); !ok {
			return
		}
	}
	s.finish(studioRequirementsData{studioWrite: s.writeHeader(s.applied())})
}
