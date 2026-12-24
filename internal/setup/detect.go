package setup

import (
	"encoding/json"
	"encoding/xml"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Installed is an SDK found in a project.
type Installed struct {
	// Package is the SDK's package name in the engine's own terms.
	Package string
	// Version is the installed version, or "" when the install does not
	// record one (a local path, for example).
	Version string
	// Path is the file that showed the install.
	Path string
}

// sdkLocations names, per engine, where FindSDK looks. It is the only engine
// knowledge in this package, and it is published in the not-installed
// diagnostic so a developer sees what was checked.
var sdkLocations = map[string][]string{
	"unity":          {"Packages/manifest.json (com.haiven.sdk)", "Packages/com.haiven.sdk"},
	"unreal":         {"Plugins/Haiven/Haiven.uplugin"},
	"godot-gdscript": {"addons/haiven/plugin.cfg"},
	"godot-dotnet":   {"*.csproj (Haiven.Sdk)", "lib/haiven/Haiven.Godot.dll and lib/haiven/Haiven.Sdk.Core.dll"},
	"dotnet":         {"*.csproj (Haiven.Sdk)"},
	"js":             {"package.json (@haiven/sdk-ts)"},
}

const (
	unityPackage  = "com.haiven.sdk"
	jsPackage     = "@haiven/sdk-ts"
	dotnetPackage = "Haiven.Sdk"
)

// DetectEngine names the engine of a project directory from the files each
// engine keeps at its root, or "" when none matches. C++ has no project file
// of its own, so it is never detected.
func DetectEngine(dir string) string {
	switch {
	case exists(dir, "Packages", "manifest.json"), exists(dir, "ProjectSettings", "ProjectVersion.txt"):
		return "unity"
	case len(glob(dir, "*.uproject")) > 0:
		return "unreal"
	case exists(dir, "project.godot"):
		if len(glob(dir, "*.csproj")) > 0 {
			return "godot-dotnet"
		}
		return "godot-gdscript"
	case exists(dir, "package.json"):
		return "js"
	case len(glob(dir, "*.csproj")) > 0, len(glob(dir, "*.sln")) > 0:
		return "dotnet"
	}
	return ""
}

// FindSDK reports the SDK installed in dir for an engine. detectable is
// false for an engine with no fixed install location.
func FindSDK(engine, dir string) (found *Installed, detectable bool) {
	switch engine {
	case "unity":
		return findUnity(dir), true
	case "unreal":
		return findUplugin(dir), true
	case "godot-gdscript":
		return findGodotAddon(dir), true
	case "godot-dotnet":
		if found := findCsproj(dir); found != nil {
			return found, true
		}
		// The Godot .NET binary download holds Haiven.Godot.dll and
		// Haiven.Sdk.Core.dll, and its install step copies them to lib/haiven.
		assemblies := filepath.Join(dir, "lib", "haiven")
		binding := filepath.Join(assemblies, "Haiven.Godot.dll")
		if regularFile(binding) && regularFile(filepath.Join(assemblies, "Haiven.Sdk.Core.dll")) {
			return &Installed{Package: "Haiven.Godot", Path: binding}, true
		}
		return nil, true
	case "dotnet":
		return findCsproj(dir), true
	case "js":
		return findNPM(dir), true
	}
	return nil, false
}

func findUnity(dir string) *Installed {
	manifest := filepath.Join(dir, "Packages", "manifest.json")
	var doc struct {
		Dependencies map[string]string `json:"dependencies"`
	}
	if readJSON(manifest, &doc) {
		if spec, ok := doc.Dependencies[unityPackage]; ok {
			return &Installed{Package: unityPackage, Version: versionIn(spec), Path: manifest}
		}
	}
	// An embedded package is a directory under Packages with no manifest entry.
	embedded := filepath.Join(dir, "Packages", unityPackage, "package.json")
	var pkg struct {
		Version string `json:"version"`
	}
	if readJSON(embedded, &pkg) {
		return &Installed{Package: unityPackage, Version: versionIn(pkg.Version), Path: embedded}
	}
	return nil
}

func findUplugin(dir string) *Installed {
	path := filepath.Join(dir, "Plugins", "Haiven", "Haiven.uplugin")
	var doc struct {
		VersionName string `json:"VersionName"`
	}
	if !exists(path) {
		return nil
	}
	readJSON(path, &doc)
	return &Installed{Package: "Haiven plugin", Version: versionIn(doc.VersionName), Path: path}
}

var cfgVersion = regexp.MustCompile(`(?m)^\s*version\s*=\s*"([^"]*)"`)

func findGodotAddon(dir string) *Installed {
	path := filepath.Join(dir, "addons", "haiven", "plugin.cfg")
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	found := &Installed{Package: "addons/haiven", Path: path}
	if m := cfgVersion.FindSubmatch(raw); m != nil {
		found.Version = versionIn(string(m[1]))
	}
	return found
}

// findCsproj reads the project files at the root and one level down, so a
// solution with the game in a subdirectory is still found.
func findCsproj(dir string) *Installed {
	paths := append(glob(dir, "*.csproj"), glob(dir, filepath.Join("*", "*.csproj"))...)
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var project struct {
			Items []struct {
				Packages []struct {
					Include        string `xml:"Include,attr"`
					Version        string `xml:"Version,attr"`
					VersionElement string `xml:"Version"`
				} `xml:"PackageReference"`
				References []struct {
					Include string `xml:"Include,attr"`
				} `xml:"Reference"`
			} `xml:"ItemGroup"`
		}
		if xml.Unmarshal(raw, &project) != nil {
			continue
		}
		for _, group := range project.Items {
			for _, ref := range group.Packages {
				if strings.EqualFold(ref.Include, dotnetPackage) {
					version := ref.Version
					if version == "" {
						version = ref.VersionElement
					}
					return &Installed{Package: dotnetPackage, Version: versionIn(version), Path: path}
				}
			}
			for _, ref := range group.References {
				name, _, _ := strings.Cut(ref.Include, ",")
				if strings.EqualFold(strings.TrimSpace(name), dotnetPackage) {
					return &Installed{Package: dotnetPackage, Path: path}
				}
			}
		}
	}
	return nil
}

func findNPM(dir string) *Installed {
	path := filepath.Join(dir, "package.json")
	var pkg struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if !readJSON(path, &pkg) {
		return nil
	}
	spec, ok := pkg.Dependencies[jsPackage]
	if !ok {
		spec, ok = pkg.DevDependencies[jsPackage]
	}
	if !ok {
		return nil
	}
	found := &Installed{Package: jsPackage, Version: versionIn(spec), Path: path}
	// The installed copy names the exact version a range or tarball resolved to.
	var installed struct {
		Version string `json:"version"`
	}
	if readJSON(filepath.Join(dir, "node_modules", "@haiven", "sdk-ts", "package.json"), &installed) && installed.Version != "" {
		found.Version = versionIn(installed.Version)
	}
	return found
}

// versionPattern finds a semantic version inside a dependency spec, such as
// "0.1.0-preview.2", "^0.1.0" or "file:com.haiven.sdk-0.1.0-preview.2-source.tgz".
// Release pre-release labels have no hyphen, so "-source" is not part of it.
var versionPattern = regexp.MustCompile(`(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z]+(?:\.[0-9A-Za-z]+)*))?`)

func versionIn(spec string) string {
	return versionPattern.FindString(spec)
}

// compareVersions orders two semantic versions found by versionPattern; a
// pre-release sorts before its release.
func compareVersions(a, b string) int {
	ma, mb := versionPattern.FindStringSubmatch(a), versionPattern.FindStringSubmatch(b)
	if ma == nil || mb == nil {
		return 0
	}
	for i := 1; i <= 3; i++ {
		if c := compareNumeric(ma[i], mb[i]); c != 0 {
			return c
		}
	}
	switch {
	case ma[4] == mb[4]:
		return 0
	case ma[4] == "":
		return 1
	case mb[4] == "":
		return -1
	}
	pa, pb := strings.Split(ma[4], "."), strings.Split(mb[4], ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		_, errA := strconv.Atoi(pa[i])
		_, errB := strconv.Atoi(pb[i])
		var c int
		switch {
		case errA == nil && errB == nil:
			c = compareNumeric(pa[i], pb[i])
		case errA == nil:
			c = -1
		case errB == nil:
			c = 1
		default:
			c = strings.Compare(pa[i], pb[i])
		}
		if c != 0 {
			return c
		}
	}
	return len(pa) - len(pb)
}

func compareNumeric(a, b string) int {
	x, _ := strconv.Atoi(a)
	y, _ := strconv.Atoi(b)
	switch {
	case x < y:
		return -1
	case x > y:
		return 1
	}
	return 0
}

func exists(parts ...string) bool {
	_, err := os.Stat(filepath.Join(parts...))
	return err == nil
}

func regularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func glob(dir, pattern string) []string {
	matches, _ := filepath.Glob(filepath.Join(dir, pattern))
	return matches
}

func readJSON(path string, v any) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return json.Unmarshal(raw, v) == nil
}
