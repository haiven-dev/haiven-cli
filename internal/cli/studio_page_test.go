package cli

import (
	"bytes"
	"encoding/json"
	"flag"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/haiven-dev/haiven-cli/internal/result"
	"github.com/haiven-dev/haiven-cli/internal/studio"
)

func TestStudioPageReads(t *testing.T) {
	app := "/v0/studios/" + studioID + "/apps/" + appID
	for _, tc := range []struct {
		args     string
		path     string
		query    string
		want     string
		isPublic bool
	}{
		{args: "get", path: app, want: oldAppDoc},
		{args: "tags list", path: app + "/tags", want: oldTagsDoc},
		{args: "links list", path: app + "/external-links", want: oldLinksDoc},
		{args: "requirements list", path: app + "/requirements", want: oldReqDoc},
		{args: "tags catalog", path: "/v0/apps/tags", want: catalogDoc, isPublic: true},
		{args: "steam-info --steam-id 1234560", path: "/v0/studios/apps/steam/import", query: "steamID=1234560", want: steamDoc},
	} {
		t.Run(tc.args, func(t *testing.T) {
			f := &studioFake{denyWrites: true, appBody: oldAppDoc, tagsBody: oldTagsDoc, linksBody: oldLinksDoc, reqBody: oldReqDoc}
			env := studioEnv()
			if tc.isPublic {
				env = nil
			}
			args := append([]string{"studio", "game"}, strings.Fields(tc.args)...)
			got := invocation{args: append(args, "--base-url", studioBaseURL, "--json"), http: f, env: env}.run(t)
			if got.exit != 0 {
				t.Fatal(got.stdout)
			}
			wantHits := 2
			if tc.isPublic {
				wantHits = 1
			}
			if len(f.hits) != wantHits || f.hits[wantHits-1].Path != tc.path || f.hits[wantHits-1].RawQuery != tc.query {
				t.Fatalf("wrong requests: %#v", f.hits)
			}
			var data studioReadData
			if err := json.Unmarshal(viewEnv(t, got.stdout).Data, &data); err != nil {
				t.Fatal(err)
			}
			var compact bytes.Buffer
			if err := json.Compact(&compact, data.Result); err != nil || compact.String() != tc.want {
				t.Fatalf("API result %s, want %s", data.Result, tc.want)
			}
		})
	}
}

func TestStudioPageWrites(t *testing.T) {
	app := "/v0/studios/" + studioID + "/apps/" + appID
	for _, tc := range []struct {
		args, suffix, method, body string
	}{
		{"tags add --tag " + actionTag + " --tag " + roguelikeTag, "/tags", http.MethodPost, `["` + actionTag + `","` + roguelikeTag + `"]`},
		{"tags remove --tag " + actionTag, "/tags", http.MethodDelete, `["` + actionTag + `"]`},
		{"links add --type website --link https://stardrift.example", "/external-links", http.MethodPost, `[{"type":"website","link":"https://stardrift.example"}]`},
		{"links update --id " + websiteLink + " --type website --link https://stardrift.example --label Store", "/external-links", http.MethodPatch, `[{"id":"` + websiteLink + `","type":"website","label":"Store","link":"https://stardrift.example"}]`},
		{"links remove --id " + websiteLink, "/external-links", http.MethodDelete, `["` + websiteLink + `"]`},
	} {
		t.Run(tc.args, func(t *testing.T) {
			args := append(append([]string{"studio", "game"}, strings.Fields(tc.args)...), "--base-url", studioBaseURL, "--json")
			unconfirmed := invocation{args: args, http: refuseNet{}, env: studioEnv()}.run(t)
			if unconfirmed.exit == 0 || !strings.Contains(unconfirmed.stdout, string(result.DiagStudioConfirmationRequired)) {
				t.Fatal(unconfirmed.stdout)
			}
			f := &studioFake{denyWrites: true}
			preview := invocation{args: append(slices.Clone(args), "--preview", "--yes"), http: f, env: studioEnv()}.run(t)
			if preview.exit != 0 || len(f.hits) != 1 {
				t.Fatalf("preview %s, requests %#v", preview.stdout, f.hits)
			}
			var plan studioPageWriteData
			if err := json.Unmarshal(viewEnv(t, preview.stdout).Data, &plan); err != nil {
				t.Fatal(err)
			}
			if plan.Applied || len(plan.Requests) != 1 || plan.Requests[0].Method != tc.method {
				t.Fatalf("preview plan %#v", plan)
			}
			f = &studioFake{}
			apply := invocation{args: append(slices.Clone(args), "--yes"), http: f, env: studioEnv()}.run(t)
			if apply.exit != 0 || len(f.hits) != 2 {
				t.Fatalf("apply %s, requests %#v", apply.stdout, f.hits)
			}
			hit := f.hits[1]
			if hit.Path != app+tc.suffix || hit.Method != tc.method || hit.Body != tc.body {
				t.Fatalf("unexpected request %#v", hit)
			}
		})
	}
}

func TestStudioPositionalsDescribeFlagsAndArguments(t *testing.T) {
	for _, tc := range []struct {
		command, input, flag string
		index                int
	}{
		{"studio game set", "field", "value", 0},
		{"studio media upload", "file", "kind", 0},
		{"studio media remove", "media-id", "yes", 0},
		{"api call", "method", "body", 0},
		{"api call", "path", "body", 1},
		{"sdk demo open", "demo", "sdk-root", 0},
	} {
		c := commands[slices.IndexFunc(commands, func(c *command) bool { return c.name == tc.command })]
		props := c.inputs["properties"].(map[string]any)
		if props[tc.input].(map[string]any)["x-haiven-position"] != tc.index ||
			props[tc.flag].(map[string]any)["x-haiven-position"] != nil {
			t.Errorf("%s reports wrong positions in %#v", tc.command, props)
		}
	}
}

func TestCommandInputsMatchFlags(t *testing.T) {
	for _, cmd := range commands {
		t.Run(cmd.name, func(t *testing.T) {
			c := call{cmd: cmd, args: []string{"--help"}, out: result.New(cmd.name, "test", result.OutcomeOK)}
			cmd.run(&c)
			if c.flagSet == nil || !c.flagSet.Parsed() {
				t.Fatal("command did not parse its flags")
			}

			properties := cmd.inputs["properties"].(map[string]any)
			c.flagSet.VisitAll(func(f *flag.Flag) {
				prop, ok := properties[f.Name].(map[string]any)
				if !ok || prop["x-haiven-position"] != nil {
					t.Errorf("--%s is missing from the input schema's flags", f.Name)
				}
			})
			for name, property := range properties {
				if property.(map[string]any)["x-haiven-position"] == nil && c.flagSet.Lookup(name) == nil {
					t.Errorf("input schema declares --%s but the command has no such flag", name)
				}
			}
		})
	}
}

func TestStudioMediaPersistsProgressBeforeLaterFailure(t *testing.T) {
	root := t.TempDir()
	for name, body := range map[string]string{"a.png": pngFile, "b.png": pngFile + "b"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"studio", "media", "upload", "--kind", "screenshot", "--base-url", studioBaseURL, "--yes", "--json", "a.png", "b.png"}
	f := &studioFake{completePlan: []int{204, 500}}
	got := runAt(root, args, studioEnv(), f)
	if got.exit == 0 || f.completeN != 2 {
		t.Fatalf("exit %d, completes %d: %s", got.exit, f.completeN, got.stdout)
	}
	row, err := studio.LoadProvenance(filepath.Join(root, "provenance.jsonl"))
	if err != nil || len(row) != 2 || row[0].MediaID != removeMediaID || row[0].File != "a.png" || row[0].Status != statusUploaded ||
		row[1].MediaID != "00000000-0000-4000-8000-000000000001" || row[1].File != "b.png" || row[1].Status != statusFailed {
		t.Fatalf("provenance %#v, %v", row, err)
	}
	var putPaths []string
	for _, hit := range f.hits {
		if hit.Method == http.MethodPut {
			putPaths = append(putPaths, hit.Path)
			if hit.Auth != "" || hit.Headers.Get("Content-Type") != "image/png" || hit.Headers.Get("Content-Disposition") != "inline" {
				t.Fatalf("incorrect signed PUT headers: %#v", hit.Headers)
			}
		}
		if hit.Method == http.MethodPost && strings.Contains(hit.Body, `"id":`) {
			t.Fatalf("sent a client media ID: %s", hit.Body)
		}
	}
	if !slices.Equal(putPaths, []string{"/shot/0", "/shot/1"}) {
		t.Fatalf("matched uploads to the wrong files: %v", putPaths)
	}

	f = &studioFake{mediaBody: `{"screenshots":[{"id":"` + removeMediaID + `","displayOrder":0}]}`}
	got = runAt(root, args, studioEnv(), f)
	if got.exit != 0 || f.count(http.MethodPut, "/shot/0") != 0 || f.count(http.MethodPut, "/shot/1") != 1 {
		t.Fatalf("retry %s, requests %#v", got.stdout, f.hits)
	}
}

func TestStudioMediaMultipartUsesServerIDsAndHeaders(t *testing.T) {
	f := &studioFake{multipart: true}
	got := runAt(writeVideo(t), videoArgs(), studioEnv(), f)
	if got.exit != 0 {
		t.Fatal(got.stdout)
	}
	var thumbnail, part, completed bool
	for _, hit := range f.hits {
		switch {
		case hit.Path == "/thumb":
			thumbnail = hit.Method == http.MethodPut && hit.Auth == "" &&
				hit.Headers.Get("Content-Type") == "image/png" && hit.Headers.Get("Content-Disposition") == "inline"
		case hit.Path == "/parts/1":
			part = hit.Method == http.MethodPut && hit.Auth == "" && hit.Headers.Get("Content-Disposition") == ""
		case strings.HasSuffix(hit.Path, "/media/complete"):
			var body completeBody
			if err := json.Unmarshal([]byte(hit.Body), &body); err != nil {
				t.Fatal(err)
			}
			completed = slices.Equal(body.MediaIDs, []string{removeMediaID}) &&
				slices.Equal(body.VideoThumbnails, []string{"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"}) &&
				len(body.Uploads) == 1 && body.Uploads[0].MediaID == removeMediaID &&
				slices.Equal(body.Uploads[0].Parts, []completePart{{PartNumber: 1, ETag: `"v1"`}})
		}
	}
	if !thumbnail || !part || !completed {
		t.Fatalf("thumbnail=%v part=%v complete=%v, requests %#v", thumbnail, part, completed, f.hits)
	}
}
