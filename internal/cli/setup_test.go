package cli

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/haiven-dev/haiven-cli/internal/guidance"
	"github.com/haiven-dev/haiven-cli/internal/result"
	"github.com/haiven-dev/haiven-cli/internal/setup"
)

// unityProject is a Unity project with the SDK installed and a valid config.
func unityProject(redirect string) fixture {
	return fixture{
		"game/Packages/manifest.json":       `{"dependencies":{"com.haiven.sdk":"file:../com.haiven.sdk-0.1.0-preview.2-source.tgz"}}`,
		"game/Assets/Resources/haiven.json": `{"environment":"sandbox","integration_id":"int_test","redirect_uri":"` + redirect + `"}`,
	}
}

const unityRedirect = "http://127.0.0.1:47615/haiven/callback"
const handoffSuccess = `{"integrationId":"int_test","displayName":"Test","completion":"redirect","redirectUri":"` + unityRedirect + `"}`

func handoffAPI(status int, body string) *fakeAPI {
	return &fakeAPI{routes: map[string]fakeResponse{"GET /v0/auth/handoff/config": {status, body}}}
}

func init() {
	check := func(args ...string) []string {
		return append(append([]string{"setup", "check", "--project", "game"}, args...), "--json")
	}
	for name, in := range map[string]invocation{
		"setup-unity":                            {args: []string{"setup", "--engine", "unity", "--json"}},
		"setup-detected":                         {args: []string{"setup", "--project", "game", "--sdk-version", "0.1.0-preview.2", "--json"}, files: unityProject(unityRedirect)},
		"setup-engine-unknown":                   {args: []string{"setup", "--json"}},
		"setup-bad-environment":                  {args: []string{"setup", "--engine", "unity", "--environment", "production", "--json"}},
		"setup-sdk-version-legacy":               {args: []string{"setup", "--engine", "unity", "--sdk-version", "0.1.0-preview.1", "--json"}},
		"setup-check-offline-ok":                 {args: check(), files: unityProject(unityRedirect)},
		"setup-check-empty-project":              {args: check("--engine", "unity"), files: fixture{"game/README.md": ""}},
		"setup-check-localhost":                  {args: check(), files: unityProject("http://localhost:47615/haiven/callback")},
		"setup-check-godot-cfg":                  {args: check(), files: fixture{"game/project.godot": "", "game/addons/haiven/plugin.cfg": "[plugin]\nversion=\"0.1.0-preview.1\"\n", "game/haiven.cfg": "[haiven]\nenvironment=\"staging\"\nintegration_id=\"int_test\"\nredirect_uri=\"http://127.0.0.1:47620/haiven/callback\"\napi_base_url=\"https://sbx.haiven.gg/v0\"\n"}},
		"setup-check-online-ok":                  {args: check("--online"), files: unityProject(unityRedirect), http: handoffAPI(200, handoffSuccess)},
		"setup-check-online-refused":             {args: check("--online"), files: unityProject(unityRedirect), http: handoffAPI(400, `{"status":400,"code":"invalid_handoff_request","reason":"redirect_not_allowed","message":"invalid game login handoff request"}`)},
		"setup-check-online-no-reason":           {args: check("--online"), files: unityProject(unityRedirect), http: handoffAPI(400, `{"status":400,"code":"invalid_handoff_request","message":"invalid game login handoff request"}`)},
		"setup-check-online-unknown-integration": {args: check("--online"), files: unityProject(unityRedirect), http: handoffAPI(400, `{"status":400,"code":"invalid_handoff_request","reason":"integration_unknown","message":"x"}`)},
		"setup-check-online-unreachable":         {args: check("--online"), files: unityProject(unityRedirect), http: &fakeAPI{err: errors.New("dial tcp: connection refused")}},
		"explain-api":                            {args: []string{"explain", "invalid_handoff_request", "--json"}},
		"explain-api-reason":                     {args: []string{"explain", "invalid_handoff_request", "--reason", "redirect_not_allowed", "--environment", "staging", "--json"}},
		"explain-ws-close":                       {args: []string{"explain", "1008:unauthorized", "--json"}},
		"explain-sdk":                            {args: []string{"explain", "redirect_uri_localhost", "--json"}},
		"explain-setup-diagnostic":               {args: []string{"explain", "setup-redirect-localhost", "--json"}},
		"explain-wrong-surface":                  {args: []string{"explain", "redirect_uri_localhost", "--surface", "rest", "--json"}},
	} {
		goldenCases[name] = in
	}
}

func decodeEnvelope(t *testing.T, stdout string) (result.Envelope, SetupData) {
	t.Helper()
	var env result.Envelope
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("%v\n%s", err, stdout)
	}
	var data struct {
		Data SetupData `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &data); err != nil {
		t.Fatal(err)
	}
	return env, data.Data
}

// The online check is one credential-free GET with fixed placeholders.
func TestSetupCheckOnlineSendsOneFixedPublicGET(t *testing.T) {
	api := handoffAPI(200, handoffSuccess)
	in := goldenCases["setup-check-online-ok"]
	in.http = api
	in.env = map[string]string{TokenEnv: "must-not-be-sent"}
	got := in.run(t)
	if got.exit != 0 {
		t.Fatalf("exit %d: %s", got.exit, got.stdout)
	}
	if len(api.seen) != 1 {
		t.Fatalf("%d requests, want exactly one", len(api.seen))
	}
	_, data := decodeEnvelope(t, got.stdout)
	if !data.Online {
		t.Fatal("setup did not report the attempted online check")
	}
	r := api.seen[0]
	if r.Method != "GET" || r.URL.Host != "sbx.haiven.gg" || r.URL.Path != "/v0/auth/handoff/config" {
		t.Fatalf("request %s %s", r.Method, r.URL)
	}
	if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
		t.Fatal("the online check sent a credential")
	}
	q := r.URL.Query()
	if q.Get("integration_id") != "int_test" || q.Get("redirect_uri") != unityRedirect || q.Get("completion") != "redirect" ||
		q.Get("state") != setup.ProbeState || q.Get("code_challenge") != setup.ProbeChallenge || q.Get("code_challenge_method") != "S256" {
		t.Fatalf("query %v", q)
	}
	// Offline makes no request at all.
	offline := goldenCases["setup-check-offline-ok"]
	offline.http = handoffAPI(200, `{}`)
	offline.run(t)
	if n := len(offline.http.(*fakeAPI).seen); n != 0 {
		t.Fatalf("offline check made %d requests", n)
	}
}

// The API's reason picks both the diagnostic and its guidance.
func TestSetupCheckMapsTheRefusalReason(t *testing.T) {
	for name, want := range map[string]struct {
		code     result.DiagnosticCode
		guidance string
	}{
		"setup-check-online-refused":             {result.DiagSetupRedirectNotRegistered, "sign-in.redirect-not-registered"},
		"setup-check-online-unknown-integration": {result.DiagSetupIntegrationUnknown, "sign-in.integration-unknown"},
		"setup-check-online-no-reason":           {result.DiagAPIHTTPError, "sign-in.handoff-request-invalid"},
		"setup-check-online-unreachable":         {result.DiagAPIUnreachable, "network.unreachable"},
	} {
		env, data := decodeEnvelope(t, goldenCases[name].run(t).stdout)
		if env.OK || len(env.Diagnostics) != 1 || env.Diagnostics[0].Code != want.code || env.Diagnostics[0].GuidanceID != want.guidance {
			t.Errorf("%s: %+v", name, env.Diagnostics)
		}
		if !strings.HasPrefix(env.Diagnostics[0].DocsURL, "https://docs.haiven.gg/") {
			t.Errorf("%s: docs %q", name, env.Diagnostics[0].DocsURL)
		}
		if data.Steps[0].Status != setup.StatusFailed {
			t.Errorf("%s: redirect step %+v", name, data.Steps[0])
		}
	}
}

func TestSetupCheckRejectsInvalidBaseURL(t *testing.T) {
	for name, baseURL := range map[string]string{
		"query":          "https://sbx.haiven.gg/v0?debug=1",
		"empty query":    "https://sbx.haiven.gg/v0?",
		"fragment":       "https://sbx.haiven.gg/v0#redirect",
		"empty fragment": "https://sbx.haiven.gg/v0#",
		"userinfo":       "https://fixture-user:fixture-password@sbx.haiven.gg/v0",
		"missing host":   "https://:443/v0",
		"escaped path":   "https://sbx.haiven.gg/%76%30",
		"invalid port":   "https://sbx.haiven.gg:65536/v0",
	} {
		t.Run(name, func(t *testing.T) {
			api := handoffAPI(200, `{}`)
			in := goldenCases["setup-check-online-ok"]
			in.http = api
			in.files = unityProject(unityRedirect)
			path := "game/Assets/Resources/haiven.json"
			in.files[path] = strings.TrimSuffix(in.files[path], "}") + `,"api_base_url":"` + baseURL + `"}`
			got := in.run(t)
			env, data := decodeEnvelope(t, got.stdout)
			if got.exit != int(result.ExitCheckFailed) || len(env.Diagnostics) != 1 || env.Diagnostics[0].Code != result.DiagSetupConfigInvalid {
				t.Fatalf("exit %d: %s", got.exit, got.stdout)
			}
			if len(api.seen) != 0 || data.Online {
				t.Fatalf("invalid base URL made %d requests (online = %t)", len(api.seen), data.Online)
			}
			if strings.Contains(got.stdout+got.stderr, baseURL) {
				t.Fatal("the setup check echoed the rejected base URL")
			}
		})
	}
}

func TestSetupCheckComparesEnvironmentHostnames(t *testing.T) {
	for _, c := range []struct {
		name, host   string
		wantSeverity result.Severity
	}{
		{"canonical", "sbx.haiven.gg", ""},
		{"canonical with default port", "sbx.haiven.gg:443", ""},
		{"canonical with case and DNS dot", "SBX.Haiven.GG.", ""},
		{"canonical with case, DNS dot and port", "SBX.Haiven.GG.:8443", ""},
		{"other environment", "haiven.gg", result.SeverityError},
		{"other environment with default port", "haiven.gg:443", result.SeverityError},
		{"other environment with case and DNS dot", "HAIVEN.GG.", result.SeverityError},
		{"other environment with case, DNS dot and port", "HAIVEN.GG.:443", result.SeverityError},
		{"mirror", "mirror.example.test:8443", result.SeverityWarning},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := goldenCases["setup-check-offline-ok"]
			in.files = unityProject(unityRedirect)
			path := "game/Assets/Resources/haiven.json"
			in.files[path] = strings.TrimSuffix(in.files[path], "}") + `,"api_base_url":"https://` + c.host + `/v0"}`
			got := in.run(t)
			env, _ := decodeEnvelope(t, got.stdout)
			if env.OK != (c.wantSeverity != result.SeverityError) {
				t.Fatalf("exit %d: %s", got.exit, got.stdout)
			}
			if c.wantSeverity == "" {
				if len(env.Diagnostics) != 0 {
					t.Errorf("canonical hostname emitted diagnostics: %+v", env.Diagnostics)
				}
				return
			}
			if len(env.Diagnostics) != 1 || env.Diagnostics[0].Code != result.DiagSetupEnvironmentMismatch ||
				env.Diagnostics[0].Severity != c.wantSeverity {
				t.Errorf("unexpected diagnostics: %+v", env.Diagnostics)
			}
		})
	}
}

type probeTransport func(*http.Request) (*http.Response, error)

func (f probeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSetupCheckDoesNotFollowHandoffRedirect(t *testing.T) {
	in := goldenCases["setup-check-online-ok"]
	requests := 0
	in.http = probeTransport(func(req *http.Request) (*http.Response, error) {
		requests++
		return &http.Response{
			StatusCode: http.StatusFound,
			Header:     http.Header{"Location": []string{"/proxy/login"}},
			Body:       io.NopCloser(strings.NewReader("")),
			Request:    req,
		}, nil
	})
	got := in.run(t)
	env, data := decodeEnvelope(t, got.stdout)
	if requests != 1 || got.exit != int(result.ExitCheckFailed) || len(env.Diagnostics) != 1 ||
		env.Diagnostics[0].Code != result.DiagAPIHTTPError || data.Steps[0].Status != setup.StatusFailed {
		t.Fatalf("requests %d, exit %d: %s", requests, got.exit, got.stdout)
	}
}

func TestSetupCheckRequiresMatchingHandoffEntry(t *testing.T) {
	for name, response := range map[string]fakeResponse{
		"accepted not completed": {http.StatusAccepted, handoffSuccess},
		"empty response":         {http.StatusOK, ""},
		"unrelated JSON":         {http.StatusOK, `{"ready":true}`},
		"malformed JSON":         {http.StatusOK, handoffSuccess + "{"},
		"HTML":                   {http.StatusOK, "<html>Sign in</html>"},
		"wrong integration":      {http.StatusOK, strings.Replace(handoffSuccess, "int_test", "int_other", 1)},
		"wrong completion":       {http.StatusOK, strings.Replace(handoffSuccess, `"redirect"`, `"copy"`, 1)},
		"wrong redirect":         {http.StatusOK, strings.Replace(handoffSuccess, unityRedirect, unityRedirect+"/other", 1)},
	} {
		t.Run(name, func(t *testing.T) {
			in := goldenCases["setup-check-online-ok"]
			api := handoffAPI(response.status, response.body)
			in.http = api
			got := in.run(t)
			env, data := decodeEnvelope(t, got.stdout)
			if len(api.seen) != 1 || got.exit != int(result.ExitCheckFailed) || len(env.Diagnostics) != 1 ||
				env.Diagnostics[0].Code != result.DiagAPIHTTPError || data.Steps[0].Status != setup.StatusFailed {
				t.Fatalf("requests %d, exit %d: %s", len(api.seen), got.exit, got.stdout)
			}
		})
	}
}

func TestSetupCommandsRunFromTheSelectedProject(t *testing.T) {
	for name, want := range map[string]string{
		"haiven custom.cfg":    "'../configs/haiven custom.cfg'",
		"haiven(dev).json":     "'../configs/haiven(dev).json'",
		"haiven[dev]*.json":    "'../configs/haiven[dev]*.json'",
		"haiven&dev.json":      "'../configs/haiven&dev.json'",
		"author's.json":        `'../configs/author'\''s.json'`,
		"haiven{version}.json": "'../configs/haiven{version}.json'",
		"haiven-default.json":  "../configs/haiven-default.json",
	} {
		t.Run(name, func(t *testing.T) {
			config := "configs/" + name
			in := invocation{
				args:  []string{"setup", "--project", "My Game", "--config", config, "--sdk-version", "0.1.0-preview.2", "--json"},
				files: fixture{"My Game/project.godot": "", "My Game/Game.csproj": "<Project/>"},
			}
			got := in.run(t)
			if got.exit != 0 {
				t.Fatalf("exit %d: %s", got.exit, got.stdout)
			}
			env, data := decodeEnvelope(t, got.stdout)
			if data.CommandWorkingDirectory != "My Game" || data.ConfigFile != config {
				t.Fatalf("unexpected command directory or config file: %+v", data)
			}
			if !strings.Contains(strings.Join(env.Next, "\n"), "cmake -E make_directory lib/haiven") {
				t.Fatalf("next does not include the relative install command: %v", env.Next)
			}
			var nested []string
			for _, step := range data.Steps {
				for _, command := range step.Commands {
					if strings.HasPrefix(command, "haiven setup") {
						nested = append(nested, command)
						if !strings.Contains(command+" ", " --config "+want+" ") || strings.Contains(command, "--project") {
							t.Errorf("command does not target the original config from the project directory: %q", command)
						}
					}
				}
			}
			if len(nested) != 2 {
				t.Fatalf("expected two nested setup commands, got %v", nested)
			}
		})
	}
}

func TestSetupQuotesVersionWithinInstallArguments(t *testing.T) {
	got := invocation{
		args: []string{"setup", "--engine", "unity", "--sdk-version", "preview(2)", "--json"},
	}.run(t)
	if got.exit != 0 {
		t.Fatalf("exit %d: %s", got.exit, got.stdout)
	}
	env, _ := decodeEnvelope(t, got.stdout)
	if len(env.Next) != 1 || !strings.Contains(env.Next[0], "download v'preview(2)'") ||
		!strings.HasSuffix(env.Next[0], "--pattern com.haiven.sdk-'preview(2)'-source.tgz") {
		t.Fatalf("unexpected install commands: %v", env.Next)
	}
}

func TestSetupUnknownEngineOffersRunnableHelp(t *testing.T) {
	for _, command := range []string{"setup", "setup check"} {
		t.Run(command, func(t *testing.T) {
			got := invocation{args: append(strings.Fields(command), "--json")}.run(t)
			env, _ := decodeEnvelope(t, got.stdout)
			want := "haiven help " + command
			if got.exit == 0 || len(env.Next) != 1 || env.Next[0] != want || len(env.Diagnostics) != 1 ||
				env.Diagnostics[0].Code != result.DiagSetupEngineUnknown || !strings.Contains(env.Diagnostics[0].Message, "unity, unreal") {
				t.Fatalf("exit %d: %s", got.exit, got.stdout)
			}
			help := invocation{args: strings.Fields(env.Next[0])[1:]}.run(t)
			if help.exit != 0 || !strings.Contains(help.stdout, "--engine") {
				t.Fatalf("help exit %d: %s", help.exit, help.stdout)
			}
		})
	}
}

func TestSetupNextKeepsUnfilledInstallTemplatesOutOfCommandsToRun(t *testing.T) {
	for _, command := range []string{"setup", "setup check"} {
		t.Run(command, func(t *testing.T) {
			in := invocation{args: append(strings.Fields(command), "--engine", "unreal", "--json")}
			env, data := decodeEnvelope(t, in.run(t).stdout)
			if len(env.Next) != 1 || env.Next[0] != "haiven help "+command {
				t.Fatalf("next = %v", env.Next)
			}
			for _, step := range data.Steps {
				if step.ID == "unreal.install" && strings.Contains(strings.Join(step.Commands, "\n"), "v{version}") {
					return
				}
			}
			t.Fatal("the install step lost its command template")
		})
	}
}

func TestSetupRecommendationsPreserveExplicitOptions(t *testing.T) {
	files := unityProject(unityRedirect)
	files["game/configs/selected.json"] = files["game/Assets/Resources/haiven.json"]
	delete(files, "game/Assets/Resources/haiven.json")
	got := invocation{
		args: []string{"setup", "check", "--project", "game", "--config", "game/configs/selected.json",
			"--environment", "staging", "--sdk-version", "0.1.0-preview.2", "--json"},
		files: files,
	}.run(t)
	env, data := decodeEnvelope(t, got.stdout)
	if got.exit != int(result.ExitCheckFailed) || data.Environment != "staging" || len(env.Diagnostics) != 1 ||
		env.Diagnostics[0].Code != result.DiagSetupEnvironmentMismatch || len(env.Next) != 1 {
		t.Fatalf("exit %d: %s", got.exit, got.stdout)
	}
	nested := 0
	for _, step := range data.Steps {
		for _, command := range step.Commands {
			if !strings.HasPrefix(command, "haiven setup ") {
				continue
			}
			nested++
			for _, flag := range []string{"--engine unity", "--config configs/selected.json", "--environment staging", "--sdk-version 0.1.0-preview.2"} {
				if !strings.Contains(command, " "+flag) {
					t.Errorf("%q is missing in %q", flag, command)
				}
			}
		}
	}
	if nested != 2 {
		t.Fatalf("expected two nested setup commands, got %d", nested)
	}
	rerun := invocation{args: append(strings.Fields(env.Next[0])[1:], "--json"), files: files, cwd: data.CommandWorkingDirectory}.run(t)
	rerunEnv, rerunData := decodeEnvelope(t, rerun.stdout)
	if rerunData.Environment != "staging" || len(rerunEnv.Diagnostics) != 1 ||
		rerunEnv.Diagnostics[0].Code != result.DiagSetupEnvironmentMismatch {
		t.Fatalf("suggested command lost the environment mismatch: %s", rerun.stdout)
	}
}

// Every diagnostic carries a fix, and every failing envelope names at least
// one next command, across every golden case.
func TestEveryDiagnosticHasAFixAndEveryFailureHasANext(t *testing.T) {
	for name, in := range goldenCases {
		var env result.Envelope
		if err := json.Unmarshal([]byte(in.run(t).stdout), &env); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, d := range env.Diagnostics {
			if strings.TrimSpace(d.Fix) == "" {
				t.Errorf("%s: diagnostic %s has no fix", name, d.Code)
			}
		}
		if !env.OK && len(env.Next) == 0 {
			t.Errorf("%s: failing envelope (%s) has no next", name, env.Code)
		}
	}
}

// A legacy release published other file names, so no command ever names one:
// --sdk-version refuses it, and an installed legacy SDK leaves {version} open.
func TestNoSetupCommandNamesALegacyRelease(t *testing.T) {
	doc, err := guidance.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Manifest.LegacyVersions) == 0 {
		t.Fatal("the embedded manifest lists no legacy_versions")
	}
	legacy := doc.Manifest.LegacyVersions[0]
	refused := invocation{args: []string{"setup", "--engine", "unity", "--sdk-version", legacy, "--json"}}.run(t)
	env, _ := decodeEnvelope(t, refused.stdout)
	if refused.exit == 0 || env.OK || len(env.Diagnostics) != 1 || env.Diagnostics[0].Code != result.DiagInvalidFlag {
		t.Fatalf("--sdk-version %s: exit %d %+v", legacy, refused.exit, env.Diagnostics)
	}
	for name, in := range goldenCases {
		if !strings.HasPrefix(name, "setup") {
			continue
		}
		_, data := decodeEnvelope(t, in.run(t).stdout)
		for _, step := range data.Steps {
			for _, command := range step.Commands {
				for _, version := range doc.Manifest.LegacyVersions {
					if strings.Contains(command, version) {
						t.Errorf("%s: %s names legacy release %s: %s", name, step.ID, version, command)
					}
				}
			}
		}
	}
}

func TestEnsureNextFallsBackToHelpOrExplain(t *testing.T) {
	usage := result.New("setup", "1", result.OutcomeOK)
	usage.Fail(result.DiagInvalidFlag, "x")
	usage.EnsureNext()
	explain := result.New("setup check", "1", result.OutcomeOK)
	explain.Fail(result.DiagSetupConfigMissing, "x")
	explain.EnsureNext()
	if usage.Next[0] != "haiven help setup" || explain.Next[0] != "haiven explain setup-config-missing" {
		t.Fatalf("next %v and %v", usage.Next, explain.Next)
	}
}

// A diagnostic's guidance id names an active record in the embedded document.
func TestDiagnosticGuidanceIDsExist(t *testing.T) {
	doc, err := guidance.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range result.GuidanceIDs() {
		if r, ok := doc.Record(id); !ok || r.Tombstone != nil {
			t.Errorf("diagnostic guidance %q has no active record", id)
		}
	}
}

// Every API and SDK code the embedded guidance maps can be explained.
func TestEveryMappedCodeIsExplained(t *testing.T) {
	doc, err := guidance.Load()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, m := range doc.Errors.Map {
		if seen[m.Code] || m.Code == "*" {
			continue
		}
		seen[m.Code] = true
		got := invocation{args: []string{"explain", m.Code, "--json"}}.run(t)
		var env struct {
			Data ExplainData `json:"data"`
		}
		if err := json.Unmarshal([]byte(got.stdout), &env); err != nil || got.exit != 0 || env.Data.Guidance == nil || env.Data.Guidance.NextStep == "" {
			t.Errorf("explain %s: exit %d %s", m.Code, got.exit, got.stdout)
		}
	}
}

// An installed Unreal plugin is "Haiven plugin <version>". The version in
// the install commands is that version, not the words before it.
func TestUnrealInstalledVersionFillsInstallCommands(t *testing.T) {
	got := invocation{
		args: []string{"setup", "--project", "game", "--json"},
		files: fixture{
			"game/Game.uproject":                 "{}",
			"game/Plugins/Haiven/Haiven.uplugin": `{"VersionName":"0.1.0-preview.2"}`,
		},
	}.run(t)
	if got.exit != 0 {
		t.Fatalf("exit %d: %s", got.exit, got.stdout)
	}
	_, data := decodeEnvelope(t, got.stdout)
	var commands []string
	for _, s := range data.Steps {
		if s.ID == "unreal.install" {
			commands = s.Commands
		}
	}
	joined := strings.Join(commands, "\n")
	for _, want := range []string{
		"gh release download v0.1.0-preview.2 --repo haiven-dev/haiven-sdk-unreal --pattern haiven-unreal-plugin-0.1.0-preview.2-source.zip",
		"cmake -E chdir Plugins cmake -E tar xf ../haiven-unreal-plugin-0.1.0-preview.2-source.zip",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("commands lack %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "{version}") || strings.Contains(joined, "plugin ") {
		t.Errorf("commands still carry a broken version:\n%s", joined)
	}
}

func TestExplainSetupConfigMissingNamesNoConfigFile(t *testing.T) {
	got := invocation{args: []string{"explain", "setup-config-missing", "--json"}}.run(t)
	if got.exit != 0 {
		t.Fatalf("exit %d: %s", got.exit, got.stdout)
	}
	if strings.Contains(got.stdout, "haiven.config.json") {
		t.Fatalf("explain names a config file no engine uses:\n%s", got.stdout)
	}
	if !strings.Contains(got.stdout, "haiven setup") {
		t.Fatalf("explain does not point at haiven setup:\n%s", got.stdout)
	}
}

func TestSetupHumanOutputSaysWhatToDoNext(t *testing.T) {
	in := goldenCases["setup-check-localhost"]
	in.args = []string{"setup", "check", "--project", "game"}
	got := in.run(t)
	if got.exit != int(result.ExitCheckFailed) {
		t.Fatalf("exit %d", got.exit)
	}
	for _, want := range []string{"failed   unity.configure", "Next: Use http://127.0.0.1:47615/haiven/callback as redirect_uri", "Run commands from game"} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("stdout lacks %q:\n%s", want, got.stdout)
		}
	}
	for _, want := range []string{"error[setup-redirect-localhost]", "docs: https://docs.haiven.gg/troubleshooting/sign-in#loopback-literal"} {
		if !strings.Contains(got.stderr, want) {
			t.Errorf("stderr lacks %q:\n%s", want, got.stderr)
		}
	}
	if lines := strings.Count(got.stdout, "\n"); lines > 8 {
		t.Errorf("human output is %d lines; keep it short:\n%s", lines, got.stdout)
	}
}
