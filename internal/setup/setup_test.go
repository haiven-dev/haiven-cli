package setup

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/haiven-dev/haiven-cli/internal/guidance"
	"github.com/haiven-dev/haiven-cli/internal/result"
)

func write(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func load(t *testing.T) guidance.Document {
	t.Helper()
	doc, err := guidance.Load()
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestDetectEngine(t *testing.T) {
	for want, files := range map[string]map[string]string{
		"unity":          {"Packages/manifest.json": "{}"},
		"unreal":         {"Game.uproject": "{}"},
		"godot-gdscript": {"project.godot": ""},
		"godot-dotnet":   {"project.godot": "", "Game.csproj": "<Project/>"},
		"js":             {"package.json": "{}"},
		"dotnet":         {"Game.csproj": "<Project/>"},
		"":               {"README.md": ""},
	} {
		if got := DetectEngine(write(t, files)); got != want {
			t.Errorf("detected %q, want %q", got, want)
		}
	}
}

func TestFindSDK(t *testing.T) {
	cases := []struct {
		engine, version string
		files           map[string]string
	}{
		{"unity", "0.1.0-preview.2", map[string]string{"Packages/manifest.json": `{"dependencies":{"com.haiven.sdk":"file:../com.haiven.sdk-0.1.0-preview.2-source.tgz"}}`}},
		{"unity", "0.1.0", map[string]string{"Packages/com.haiven.sdk/package.json": `{"version":"0.1.0"}`}},
		{"unreal", "0.1.0-preview.2", map[string]string{"Plugins/Haiven/Haiven.uplugin": `{"VersionName":"0.1.0-preview.2"}`}},
		{"godot-gdscript", "0.1.0-preview.2", map[string]string{"addons/haiven/plugin.cfg": "[plugin]\nversion=\"0.1.0-preview.2\"\n"}},
		{"godot-dotnet", "", map[string]string{"lib/haiven/Haiven.Godot.dll": "MZ", "lib/haiven/Haiven.Sdk.Core.dll": "MZ"}},
		{"godot-dotnet", "", map[string]string{"Game.csproj": `<Project><ItemGroup><Reference Include="Haiven.Sdk" /></ItemGroup></Project>`}},
		{"dotnet", "0.1.0-preview.2", map[string]string{"src/Game.csproj": `<Project><ItemGroup><PackageReference Include="Haiven.Sdk" Version="0.1.0-preview.2" /></ItemGroup></Project>`}},
		{"js", "0.1.0-preview.3", map[string]string{"package.json": `{"dependencies":{"@haiven/sdk-ts":"^0.1.0-preview.2"}}`, "node_modules/@haiven/sdk-ts/package.json": `{"version":"0.1.0-preview.3"}`}},
	}
	for _, c := range cases {
		found, detectable := FindSDK(c.engine, write(t, c.files))
		if !detectable || found == nil {
			t.Errorf("%s: not found in %v", c.engine, c.files)
			continue
		}
		if found.Version != c.version {
			t.Errorf("%s: version %q, want %q", c.engine, found.Version, c.version)
		}
	}
	if found, _ := FindSDK("unity", write(t, map[string]string{"Packages/manifest.json": `{"dependencies":{}}`})); found != nil {
		t.Errorf("found %+v in a project without the SDK", found)
	}
	if _, detectable := FindSDK("cpp", t.TempDir()); detectable {
		t.Error("cpp has no install location to read")
	}
}

func TestFindGodotDotnetRejectsIncompleteInstall(t *testing.T) {
	for _, files := range []map[string]string{
		{"lib/haiven/Haiven.Godot.dll": "MZ"},
		{"lib/haiven/Haiven.Sdk.Core.dll": "MZ"},
		{"lib/haiven/Haiven.Godot.dll": "MZ", "lib/haiven/Haiven.Sdk.Core.dll/README.md": ""},
		{"addons/haiven/plugin.cfg": "[plugin]\nversion=\"0.1.0-preview.2\"\n"},
	} {
		if found, detectable := FindSDK("godot-dotnet", write(t, files)); found != nil || !detectable {
			t.Errorf("found %+v (detectable: %t) in incomplete Godot .NET install %v", found, detectable, files)
		}
	}
}

func TestCompareVersions(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"0.1.0-preview.1", "0.1.0-preview.2", -1},
		{"0.1.0-preview.10", "0.1.0-preview.2", 1},
		{"0.1.0", "0.1.0-preview.2", 1},
		{"0.2.0-preview.1", "0.1.0", 1},
		{"0.1.0-preview.2", "0.1.0-preview.2", 0},
	} {
		if got := compareVersions(c.a, c.b); (got > 0) != (c.want > 0) || (got < 0) != (c.want < 0) {
			t.Errorf("compare(%s, %s) = %d, want sign %d", c.a, c.b, got, c.want)
		}
	}
}

// Every format the setup manifest names reads to the same config.
func TestConfigFormats(t *testing.T) {
	doc := load(t)
	want := Config{Environment: "sandbox", IntegrationID: "int_1", RedirectURI: "http://127.0.0.1:47620/haiven/callback"}
	for engine, files := range map[string]map[string]string{
		"unity":          {"Assets/Resources/haiven.json": `{"environment":"sandbox","integration_id":"int_1","redirect_uri":"http://127.0.0.1:47620/haiven/callback"}`},
		"unreal":         {"Config/DefaultGame.ini": "[/Script/Engine.GameSession]\nenvironment=\"staging\"\n\n[/Script/Haiven.HaivenSettings]\n; downloaded from Studio\nenvironment=\"sandbox\"\nintegration_id=\"int_1\"\nredirect_uri=\"http://127.0.0.1:47620/haiven/callback\"\n"},
		"godot-gdscript": {"haiven.cfg": "[haiven]\n\nenvironment=\"sandbox\"\nintegration_id=\"int_1\"\nredirect_uri=\"http://127.0.0.1:47620/haiven/callback\"\n"},
		"js":             {"haiven.json": `{"environment":"sandbox","integration_id":"int_1","redirect_uri":"http://127.0.0.1:47620/haiven/callback"}`},
	} {
		e, ok := doc.Engine(engine)
		if !ok {
			t.Fatalf("no engine %s", engine)
		}
		dir := write(t, files)
		cfg, diags, found := loadConfig(doc, e, filepath.Join(dir, filepath.FromSlash(e.ConfigFile.Path)))
		if !found || len(diags) != 0 || cfg == nil || *cfg != want {
			t.Errorf("%s: found %v diags %+v cfg %+v", engine, found, diags, cfg)
		}
	}
	unreal, _ := doc.Engine("unreal")
	dir := write(t, map[string]string{"Config/DefaultGame.ini": "[/Script/Engine.GameSession]\nx=1\n"})
	if _, diags, found := loadConfig(doc, unreal, filepath.Join(dir, "Config", "DefaultGame.ini")); !found || len(diags) != 1 || diags[0].Code != result.DiagSetupConfigInvalid {
		t.Errorf("a file without the Haiven section: found %v diags %+v", found, diags)
	}
}

func codes(diags []result.Diagnostic) map[result.DiagnosticCode]result.Severity {
	out := map[result.DiagnosticCode]result.Severity{}
	for _, d := range diags {
		out[d.Code] = d.Severity
	}
	return out
}

func TestValidateConfig(t *testing.T) {
	doc := load(t)
	unity, _ := doc.Engine("unity")
	js, _ := doc.Engine("js")
	dotnet, _ := doc.Engine("dotnet")
	ok := Config{Environment: "sandbox", IntegrationID: "int_1", RedirectURI: "http://127.0.0.1:47615/haiven/callback"}
	cases := []struct {
		name   string
		engine guidance.Engine
		edit   func(*Config)
		want   map[result.DiagnosticCode]result.Severity
	}{
		{"valid", unity, func(*Config) {}, map[result.DiagnosticCode]result.Severity{}},
		{"localhost", unity, func(c *Config) { c.RedirectURI = "http://localhost:47615/haiven/callback" }, map[result.DiagnosticCode]result.Severity{result.DiagSetupRedirectLocalhost: result.SeverityError}},
		{"localhost with DNS dot", dotnet, func(c *Config) { c.RedirectURI = "http://LOCALHOST.:47615/haiven/callback" }, map[result.DiagnosticCode]result.Severity{result.DiagSetupRedirectLocalhost: result.SeverityError}},
		{"remote redirect for dotnet", dotnet, func(c *Config) { c.RedirectURI = "https://game.example.test/callback" }, map[result.DiagnosticCode]result.Severity{}},
		{"web redirect is fine for js", js, func(c *Config) { c.RedirectURI = "http://localhost:5173/callback" }, map[result.DiagnosticCode]result.Severity{}},
		{"missing integration", unity, func(c *Config) { c.IntegrationID = "" }, map[result.DiagnosticCode]result.Severity{result.DiagSetupConfigInvalid: result.SeverityError}},
		{"unknown environment", unity, func(c *Config) { c.Environment = "prod" }, map[result.DiagnosticCode]result.Severity{result.DiagSetupConfigInvalid: result.SeverityError}},
		{"unavailable environment", unity, func(c *Config) { c.Environment = "production" }, map[result.DiagnosticCode]result.Severity{result.DiagSetupConfigInvalid: result.SeverityError}},
		{"base url on another environment", unity, func(c *Config) { c.APIBaseURL = "https://haiven.gg/v0" }, map[result.DiagnosticCode]result.Severity{result.DiagSetupEnvironmentMismatch: result.SeverityError}},
		{"base url on a mirror", unity, func(c *Config) { c.APIBaseURL = "https://mirror.example.test/v0" }, map[result.DiagnosticCode]result.Severity{result.DiagSetupEnvironmentMismatch: result.SeverityWarning}},
		{"base url malformed", unity, func(c *Config) { c.APIBaseURL = "http://sbx.haiven.gg" }, map[result.DiagnosticCode]result.Severity{result.DiagSetupConfigInvalid: result.SeverityError}},
	}
	for _, c := range cases {
		cfg := ok
		c.edit(&cfg)
		got := codes(validateConfig(doc, c.engine, cfg, ""))
		if len(got) != len(c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
			continue
		}
		for code, severity := range c.want {
			if got[code] != severity {
				t.Errorf("%s: got %v, want %v", c.name, got, c.want)
			}
		}
	}
}

// setup reports an unmet step as pending; setup check reports it failed.
func TestStrictTurnsUnmetIntoFailures(t *testing.T) {
	doc := load(t)
	dir := write(t, map[string]string{"Packages/manifest.json": `{"dependencies":{}}`})
	guide := Run(context.Background(), doc, Options{ProjectDir: dir})
	check := Run(context.Background(), doc, Options{ProjectDir: dir, Strict: true})
	if guide.Engine.ID != "unity" || len(guide.Diagnostics) != 0 {
		t.Fatalf("guide: engine %q diagnostics %+v", guide.Engine.ID, guide.Diagnostics)
	}
	got := codes(check.Diagnostics)
	if got[result.DiagSetupSDKNotInstalled] != result.SeverityError || got[result.DiagSetupConfigMissing] != result.SeverityError {
		t.Fatalf("check diagnostics %+v", check.Diagnostics)
	}
	for _, s := range check.Steps {
		if s.Check == guidance.CheckRedirectRegistered && (s.Status != StatusSkipped || s.Reason != ReasonOffline) {
			t.Fatalf("offline redirect step %+v", s)
		}
	}
}

func TestProbeIsFixed(t *testing.T) {
	if len(ProbeState) < 16 || len(ProbeChallenge) != 43 {
		t.Fatalf("state %d bytes, challenge %d characters", len(ProbeState), len(ProbeChallenge))
	}
	got := ProbeURL("https://sbx.haiven.gg/v0", Config{IntegrationID: "int_1", RedirectURI: "http://127.0.0.1:47615/haiven/callback"})
	want := "https://sbx.haiven.gg/v0/auth/handoff/config?code_challenge=" + ProbeChallenge + "&code_challenge_method=S256&completion=redirect&integration_id=int_1&redirect_uri=http%3A%2F%2F127.0.0.1%3A47615%2Fhaiven%2Fcallback&state=" + ProbeState
	if got != want {
		t.Fatalf("probe URL\n got %s\nwant %s", got, want)
	}
}
