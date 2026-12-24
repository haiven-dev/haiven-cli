// Package guidance carries the error guidance and setup manifest this CLI
// build trusts: what each API, realtime and SDK error code means, the next
// step, and the ordered setup per engine. The document is generated outside
// this module and embedded with a pinned digest, so a build never reads it
// from the network or from another repository.
package guidance

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
)

// Schema is the identifier of the embedded document.
const Schema = "haiven.dev/guidance/v0"

// ErrIntegrity reports an embedded document whose digest or shape is wrong.
var ErrIntegrity = errors.New("guidance integrity check failed")

//go:embed guidance.json
var embedded []byte

// Record is one guidance record. Its ID is stable; the wording may change.
type Record struct {
	ID        string     `json:"id"`
	What      string     `json:"what"`
	Cause     string     `json:"cause"`
	NextStep  string     `json:"next_step"`
	Action    string     `json:"action"`
	Docs      string     `json:"docs"`
	CLI       string     `json:"cli,omitempty"`
	Studio    string     `json:"studio,omitempty"`
	Tombstone *Tombstone `json:"tombstone,omitempty"`
}

// Tombstone marks a withdrawn record whose ID stays reserved.
type Tombstone struct {
	Reason     string `json:"reason"`
	ReplacedBy string `json:"replaced_by,omitempty"`
}

// Mapping pairs one surface and code, and optionally a reason, with a record.
type Mapping struct {
	Surface  string `json:"surface"`
	Code     string `json:"code"`
	Reason   string `json:"reason,omitempty"`
	Guidance string `json:"guidance"`
	Via      string `json:"via"`
	Category string `json:"category,omitempty"`
}

// Errors is the error-guidance table.
type Errors struct {
	GuidanceVersion string    `json:"guidance_version"`
	Fallback        string    `json:"fallback"`
	Records         []Record  `json:"records"`
	Map             []Mapping `json:"map"`
}

// Document is the verified embedded document. Onboarding is the setup
// manifest with release asset names resolved; Manifest is the same manifest
// decoded.
type Document struct {
	Schema     string          `json:"schema"`
	Errors     Errors          `json:"errors"`
	Onboarding json.RawMessage `json:"onboarding"`
	Manifest   Manifest        `json:"-"`
	Digest     string          `json:"-"`
}

// Manifest is the setup manifest: environments, canonical config keys and
// the ordered setup steps per engine. LegacyVersions are SDK releases
// published before the current download names: their files do not match
// the resolved asset names, so no `{version}` placeholder may take them.
type Manifest struct {
	GuidanceVersion    string        `json:"guidance_version"`
	LegacyVersions     []string      `json:"legacy_versions"`
	DefaultEnvironment string        `json:"default_environment"`
	Environments       []Environment `json:"environments"`
	ConfigKeys         []ConfigKey   `json:"config_keys"`
	Engines            []Engine      `json:"engines"`
}

// Environment is one Haiven environment with its derived URLs. An
// unavailable environment has no URLs.
type Environment struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Available  bool   `json:"available"`
	Host       string `json:"host"`
	Origin     string `json:"origin"`
	DocsOrigin string `json:"docs_origin"`
	REST       string `json:"rest"`
	Realtime   string `json:"realtime"`
	SignIn     string `json:"sign_in"`
	Exchange   string `json:"exchange"`
	Note       string `json:"note"`
}

// ConfigKey is one canonical game config key.
type ConfigKey struct {
	Key         string `json:"key"`
	Required    bool   `json:"required"`
	Description string `json:"description"`
}

// Engine is one engine's setup.
type Engine struct {
	ID              string           `json:"id"`
	Title           string           `json:"title"`
	SDKTarget       string           `json:"sdk_target"`
	DefaultRedirect string           `json:"default_redirect"`
	Install         map[string]Asset `json:"install"`
	ConfigFile      ConfigFile       `json:"config_file"`
	Steps           []Step           `json:"steps"`
}

// ConfigFile is where the game config Studio hands over lives in a project,
// relative to its root, and its format: json, ini (an Unreal config section)
// or godot-cfg (a Godot ConfigFile section). Section has no brackets.
type ConfigFile struct {
	Path    string `json:"path"`
	Format  string `json:"format"`
	Section string `json:"section,omitempty"`
}

// The config file formats.
const (
	FormatJSON     = "json"
	FormatINI      = "ini"
	FormatGodotCfg = "godot-cfg"
)

// Asset is a release download.
type Asset struct {
	ID     string `json:"id"`
	File   string `json:"file"`
	Kind   string `json:"kind"`
	Target string `json:"target"`
}

// Step is one ordered setup step. Check names what verifies it.
type Step struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Check      string   `json:"check"`
	Commands   []string `json:"commands"`
	ConfigKeys []string `json:"config_keys"`
	Docs       string   `json:"docs"`
	Studio     string   `json:"studio,omitempty"`
	Guidance   []string `json:"guidance"`
}

// The step checks the manifest uses.
const (
	CheckSDKInstalled       = "sdk-installed"
	CheckConfigValid        = "config-valid"
	CheckRedirectRegistered = "redirect-registered"
	CheckFirstConnection    = "first-connection"
)

// Surfaces lists the error surfaces in the order explain reports them.
var Surfaces = []string{"rest", "http-status", "ws", "ws-close", "sdk"}

// Load returns the embedded document after checking it against EmbeddedDigest.
func Load() (Document, error) {
	return verify(embedded, EmbeddedDigest)
}

func verify(body []byte, want string) (Document, error) {
	sum := sha256.Sum256(body)
	digest := "sha256:" + hex.EncodeToString(sum[:])
	if digest != want {
		return Document{}, fmt.Errorf("%w: digest %s, want %s", ErrIntegrity, digest, want)
	}
	var document Document
	decoder := json.NewDecoder(bytes.NewReader(body))
	if err := decoder.Decode(&document); err != nil {
		return Document{}, fmt.Errorf("%w: %w", ErrIntegrity, err)
	}
	if document.Schema != Schema {
		return Document{}, fmt.Errorf("%w: schema %q, want %q", ErrIntegrity, document.Schema, Schema)
	}
	if err := json.Unmarshal(document.Onboarding, &document.Manifest); err != nil {
		return Document{}, fmt.Errorf("%w: onboarding: %w", ErrIntegrity, err)
	}
	document.Digest = digest
	return document, nil
}

// Record returns the record for a guidance ID.
func (d Document) Record(id string) (Record, bool) {
	for _, record := range d.Errors.Records {
		if record.ID == id {
			return record, true
		}
	}
	return Record{}, false
}

// Lookup returns the guidance ID for a surface and code: the mapping with the
// reason, then the one without it, then the fallback.
func (d Document) Lookup(surface, code, reason string) string {
	general := d.Errors.Fallback
	for _, mapping := range d.Errors.Map {
		if mapping.Surface != surface || mapping.Code != code {
			continue
		}
		switch {
		case mapping.Reason == "":
			general = mapping.Guidance
		case reason != "" && mapping.Reason == reason:
			return mapping.Guidance
		}
	}
	return general
}

// Engine returns the setup of one engine.
func (d Document) Engine(id string) (Engine, bool) {
	for _, engine := range d.Manifest.Engines {
		if engine.ID == id {
			return engine, true
		}
	}
	return Engine{}, false
}

// EngineIDs lists the engines in manifest order.
func (d Document) EngineIDs() []string {
	ids := make([]string, len(d.Manifest.Engines))
	for i, engine := range d.Manifest.Engines {
		ids[i] = engine.ID
	}
	return ids
}

// IsLegacyVersion reports whether version is an SDK release published before
// the current download names, whose files the manifest's commands cannot name.
func (d Document) IsLegacyVersion(version string) bool {
	for _, legacy := range d.Manifest.LegacyVersions {
		if legacy == version {
			return true
		}
	}
	return false
}

// Environment returns one environment, available or not.
func (d Document) Environment(id string) (Environment, bool) {
	for _, environment := range d.Manifest.Environments {
		if environment.ID == id {
			return environment, true
		}
	}
	return Environment{}, false
}

// AvailableEnvironmentIDs lists the environments a game can use.
func (d Document) AvailableEnvironmentIDs() []string {
	var ids []string
	for _, environment := range d.Manifest.Environments {
		if environment.Available {
			ids = append(ids, environment.ID)
		}
	}
	return ids
}

// playerDocsOrigin is the docs site a Haiven user opens. Published links
// do not send that reader to another host.
func (d Document) playerDocsOrigin() string {
	for _, environment := range d.Manifest.Environments {
		if environment.Origin == "https://haiven.gg" && environment.DocsOrigin != "" {
			return environment.DocsOrigin
		}
	}
	return ""
}

// DocsURL joins a docs path to https://docs.haiven.gg. `environment` is
// only a fallback when that site is absent from the manifest.
func (d Document) DocsURL(environment, path string) string {
	if path == "" {
		return ""
	}
	if origin := d.playerDocsOrigin(); origin != "" {
		return origin + path
	}
	if env, ok := d.Environment(environment); ok && env.DocsOrigin != "" {
		return env.DocsOrigin + path
	}
	if env, ok := d.Environment(d.Manifest.DefaultEnvironment); ok {
		return env.DocsOrigin + path
	}
	return path
}

// Mappings returns every mapping of a code, on every surface, in map order.
func (d Document) Mappings(code string) []Mapping {
	var out []Mapping
	for _, mapping := range d.Errors.Map {
		if mapping.Code == code {
			out = append(out, mapping)
		}
	}
	return out
}
