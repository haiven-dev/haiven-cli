package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/haiven-dev/haiven-cli/internal/result"
	"github.com/haiven-dev/haiven-cli/internal/studio"
)

func studioPageCommands() []*command {
	commands := []*command{
		{
			name: "studio game tags catalog", network: true,
			usage:   "haiven studio game tags catalog [--base-url url]",
			summary: "List the public tag catalog without a studio key.",
			inputs:  inputSchema(map[string]any{"base-url": strProp("API base URL. Defaults to HAIVEN_API_URL.")}),
			data:    studioReadData{}, run: runStudioTagCatalog,
		},
		{
			name: "studio game steam-info", network: true,
			usage:   "haiven studio game steam-info --steam-id id [--base-url url]",
			summary: "Read Steam store metadata and media URLs.",
			inputs:  inputSchema(map[string]any{"base-url": strProp("API base URL. Defaults to HAIVEN_API_URL."), "steam-id": strProp("Steam app id")}, "steam-id"),
			data:    studioReadData{}, run: runStudioSteamInfo,
		},
	}
	for _, read := range []struct{ name, path, summary string }{
		{"get", "", "Read the game page."},
		{"tags list", "/tags", "List the game's tags."},
		{"links list", "/external-links", "List the game's external links."},
		{"requirements list", "/requirements", "List the game's system requirements."},
	} {
		commands = append(commands, &command{
			name: "studio game " + read.name, network: true,
			usage:   "haiven studio game " + read.name + " [--game uuid] [--base-url url]",
			summary: read.summary, inputs: inputSchema(studioPageInputs(false)),
			data: studioReadData{}, run: func(c *call) { runStudioPageRead(c, read.path) },
		})
	}
	commands = append(commands,
		studioIDsCommand("tags add", "/tags", http.MethodPost, "tag", "Add tags by ID."),
		studioIDsCommand("tags remove", "/tags", http.MethodDelete, "tag", "Remove tags by ID."),
		studioLinkCommand("add", http.MethodPost, "Add one external link."),
		studioLinkCommand("update", http.MethodPatch, "Update one external link by ID."),
		studioIDsCommand("links remove", "/external-links", http.MethodDelete, "id", "Remove external links by ID."),
	)
	return commands
}

func studioPageInputs(write bool) map[string]any {
	props := map[string]any{
		"game":     strProp("app UUID, when the key is not bound to a game"),
		"base-url": strProp("API base URL. Defaults to HAIVEN_API_URL."),
	}
	if write {
		props["preview"] = boolProp("plan the request without sending it")
		props["yes"] = boolProp("send the request")
	}
	return props
}

func studioIDsCommand(name, path, method, flagName, summary string) *command {
	props := studioPageInputs(true)
	props[flagName] = strList("resource UUID; repeat for each resource")
	return &command{
		name: "studio game " + name, network: true, writes: true, destructive: method == http.MethodDelete,
		usage:   "haiven studio game " + name + " --" + flagName + " uuid [--" + flagName + " uuid] [--game uuid] [--base-url url] [--preview|--yes]",
		summary: summary, inputs: inputSchema(props, flagName),
		data: studioPageWriteData{}, run: func(c *call) { runStudioIDsWrite(c, path, method, flagName) },
	}
}

func studioLinkCommand(name, method, summary string) *command {
	props := studioPageInputs(true)
	props["type"] = strProp("external link type")
	props["link"] = strProp("external link URL")
	props["label"] = strProp("external link label")
	required := []string{"type", "link"}
	idUsage := ""
	if method == http.MethodPatch {
		props["id"] = strProp("link UUID")
		required = append(required, "id")
		idUsage = " --id uuid"
	}
	return &command{
		name: "studio game links " + name, network: true, writes: true,
		usage:   "haiven studio game links " + name + idUsage + " --type type --link url [--label text] [--game uuid] [--base-url url] [--preview|--yes]",
		summary: summary, inputs: inputSchema(props, required...),
		data: studioPageWriteData{}, run: func(c *call) { runStudioLinkWrite(c, method) },
	}
}

func runStudioTagCatalog(c *call) {
	fs := c.flags()
	base := fs.String("base-url", "", "API base URL")
	if _, ok := c.parse(fs, 0, 0); !ok {
		return
	}
	s, ok := c.openStudioClient(*base, false)
	if ok {
		s.readPage(catalogPath, nil, false)
	}
}

func runStudioSteamInfo(c *call) {
	fs := c.flags()
	base := fs.String("base-url", "", "API base URL")
	steamID := fs.String("steam-id", "", "Steam app id")
	if _, ok := c.parse(fs, 0, 0); !ok {
		return
	}
	id, ok := c.steamAppID(*steamID)
	if !ok {
		return
	}
	s, ok := c.openStudio(*base)
	if ok && s.connect("", "", gameNone) {
		s.readPage(steamImportPath, url.Values{"steamID": {id}}, true)
	}
}

func runStudioPageRead(c *call, path string) {
	fs := c.flags()
	base := fs.String("base-url", "", "API base URL")
	game := fs.String("game", "", "app UUID")
	if _, ok := c.parse(fs, 0, 0); !ok || !c.checkStudioGameFlag(*game) {
		return
	}
	s, ok := c.openStudio(*base)
	if ok && s.connect(permEditApp, *game, gameRequired) {
		s.readPage(s.appPath(path), nil, true)
	}
}

func (s *studioRun) readPage(path string, query url.Values, auth bool) {
	var data json.RawMessage
	if !s.getAuth(path, query, &data, auth) {
		return
	}
	if len(data) == 0 {
		s.assignError()
		s.c.out.Fail(result.DiagInternalError, "GET %s did not return JSON", path)
		return
	}
	s.c.out.Data = studioReadData{GameID: s.gameID, Result: data, Contract: studio.Contract()}
	s.c.human = func(w io.Writer) { fmt.Fprintln(w, string(data)) }
}

func runStudioIDsWrite(c *call, path, method, flagName string) {
	fs := c.flags()
	base := fs.String("base-url", "", "API base URL")
	game := fs.String("game", "", "app UUID")
	preview := fs.Bool("preview", false, "plan the request")
	yes := fs.Bool("yes", false, "send the request")
	var ids repeatStrings
	fs.Var(&ids, flagName, "resource UUID")
	if _, ok := c.parse(fs, 0, 0); !ok || !c.checkStudioGameFlag(*game) {
		return
	}
	if len(ids) == 0 {
		c.out.Fail(result.DiagInvalidFlag, "pass --%s with a UUID", flagName)
		return
	}
	for _, id := range ids {
		if !uuidOK(id) {
			c.out.Fail(result.DiagInvalidFlag, "%s must be a UUID", flagName)
			return
		}
	}
	c.writeStudioPage(*base, *game, *preview, *yes, method, path, ids)
}

func runStudioLinkWrite(c *call, method string) {
	fs := c.flags()
	base := fs.String("base-url", "", "API base URL")
	game := fs.String("game", "", "app UUID")
	preview := fs.Bool("preview", false, "plan the request")
	yes := fs.Bool("yes", false, "send the request")
	linkType := fs.String("type", "", "external link type")
	link := fs.String("link", "", "external link URL")
	label := fs.String("label", "", "external link label")
	var id string
	if method == http.MethodPatch {
		fs.StringVar(&id, "id", "", "link UUID")
	}
	if _, ok := c.parse(fs, 0, 0); !ok || !c.checkStudioGameFlag(*game) {
		return
	}
	if strings.TrimSpace(*linkType) == "" || strings.TrimSpace(*link) == "" {
		c.out.Fail(result.DiagInvalidFlag, "type and link are required")
		return
	}
	var body any
	if method == http.MethodPatch {
		if !uuidOK(id) {
			c.out.Fail(result.DiagInvalidFlag, "id must be a UUID")
			return
		}
		body = []linkPatch{{ID: id, Type: *linkType, Link: *link, Label: labelPtr(*label)}}
	} else {
		body = []linkCreate{{Type: *linkType, Link: *link, Label: labelPtr(*label)}}
	}
	c.writeStudioPage(*base, *game, *preview, *yes, method, "/external-links", body)
}

func (c *call) checkStudioGameFlag(game string) bool {
	if game == "" || uuidOK(game) {
		return true
	}
	c.out.Fail(result.DiagInvalidFlag, "game must be a UUID")
	return false
}

func (c *call) writeStudioPage(base, game string, preview, yes bool, method, path string, body any) {
	s, ok := c.openStudio(base)
	if !ok || !s.confirm(preview, yes) || !s.connect(permEditApp, game, gameRequired) {
		return
	}
	resp, ok := s.send(method, s.appPath(path), body, nil)
	if !ok {
		return
	}
	data := studioPageWriteData{studioWrite: s.writeHeader(s.applied())}
	if resp != nil && len(resp.Body) > 0 {
		if err := decodeBody(resp, &data.Result); err != nil {
			s.assignError()
			c.out.Fail(result.DiagInternalError, "reading %s %s: %v", method, s.appPath(path), err)
			return
		}
	}
	s.finish(data)
}
