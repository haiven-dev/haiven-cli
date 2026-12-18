package cli

import (
	"encoding/json"

	"github.com/invopop/jsonschema"

	"github.com/haiven-dev/haiven-cli/internal/studio"
)

// studioGameSchemaID is the schema value stored in a studio game file.
const studioGameSchemaID = "haiven.dev/studio-game/v1"

// studioShaped is a command payload whose schema allows either the success
// object or a contract-only error object.
type studioShaped interface {
	studioSchema(strict bool) *jsonschema.Schema
}

// studioGameFile is the TOML game file, reflected as schemas/studio-game.schema.json.
type studioGameFile struct {
	Schema           string            `json:"schema" toml:"schema"`
	GameID           string            `json:"game_id" toml:"game_id"`
	Name             string            `json:"name,omitempty" toml:"name,omitempty"`
	Publishers       []string          `json:"publishers,omitempty" toml:"publishers,omitempty"`
	ShortDescription string            `json:"short_description,omitempty" toml:"short_description,omitempty"`
	LongDescription  string            `json:"long_description,omitempty" toml:"long_description,omitempty"`
	Tags             []string          `json:"tags,omitempty" toml:"tags,omitempty"`
	Links            []studioGameLink  `json:"links,omitempty" toml:"links,omitempty"`
	Requirements     []studioGameReq   `json:"requirements,omitempty" toml:"requirements,omitempty"`
	Source           *studioGameSource `json:"source,omitempty" toml:"source,omitempty"`
}

type studioGameLink struct {
	Type  string `json:"type" toml:"type"`
	Label string `json:"label,omitempty" toml:"label,omitempty"`
	Link  string `json:"link" toml:"link"`
}

type studioGameReq struct {
	Platform  string `json:"platform" toml:"platform"`
	Level     string `json:"level" toml:"level" jsonschema:"enum=minimum,enum=recommended"`
	OS        string `json:"os,omitempty" toml:"os,omitempty"`
	Processor string `json:"processor,omitempty" toml:"processor,omitempty"`
	Memory    string `json:"memory,omitempty" toml:"memory,omitempty"`
	Graphics  string `json:"graphics,omitempty" toml:"graphics,omitempty"`
	Storage   string `json:"storage,omitempty" toml:"storage,omitempty"`
	Notes     string `json:"notes,omitempty" toml:"notes,omitempty"`
}

type studioGameSource struct {
	Kind string `json:"kind" toml:"kind"`
	Ref  string `json:"ref" toml:"ref"`
}

type studioParty struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type studioGame struct {
	ID       string `json:"id"`
	PublicID int64  `json:"public_id"`
	Name     string `json:"name"`
}

type studioResponse struct {
	Status int    `json:"status"`
	Code   string `json:"code"`
}

type studioRequest struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Body   any    `json:"body,omitempty"`
	Before any    `json:"before,omitempty"`
	Status int    `json:"status,omitempty"`
}

// studioErrorData is assigned when a studio command stops before it has a
// success payload. Requests lists writes the API already answered.
type studioErrorData struct {
	Contract studio.Info     `json:"contract"`
	GameID   string          `json:"game_id,omitempty"`
	Requests []studioRequest `json:"requests,omitempty"`
	Response *studioResponse `json:"response,omitempty"`
}

type studioWrite struct {
	GameID   string          `json:"game_id"`
	Applied  bool            `json:"applied"`
	Requests []studioRequest `json:"requests"`
	Contract studio.Info     `json:"contract"`
	Response *studioResponse `json:"response,omitempty"`
}

type studioReadData struct {
	GameID   string          `json:"game_id,omitempty"`
	Result   json.RawMessage `json:"result"`
	Contract studio.Info     `json:"contract"`
}

func (studioReadData) studioSchema(strict bool) *jsonschema.Schema {
	return studioCommandSchema(studioReadData{}, strict)
}

type studioPageWriteData struct {
	studioWrite
	Result json.RawMessage `json:"result,omitempty"`
}

func (studioPageWriteData) studioSchema(strict bool) *jsonschema.Schema {
	return studioCommandSchema(studioPageWriteData{}, strict)
}

type studioWhoamiData struct {
	KeyID       string          `json:"key_id"`
	KeyPrefix   string          `json:"key_prefix"`
	Studio      studioParty     `json:"studio"`
	Game        *studioGame     `json:"game" jsonschema:"nullable"`
	Permissions []string        `json:"permissions"`
	ExpiresAt   string          `json:"expires_at"`
	BaseURL     string          `json:"base_url"`
	Contract    studio.Info     `json:"contract"`
	Response    *studioResponse `json:"response,omitempty"`
}

func (studioWhoamiData) studioSchema(strict bool) *jsonschema.Schema {
	return studioCommandSchema(studioWhoamiData{}, strict)
}

type studioCreateData struct {
	studioWrite
}

func (studioCreateData) studioSchema(strict bool) *jsonschema.Schema {
	return studioCommandSchema(studioCreateData{}, strict)
}

type studioImportData struct {
	SteamID  string          `json:"steam_id"`
	Out      string          `json:"out"`
	Applied  bool            `json:"applied"`
	File     string          `json:"file"`
	Requests []studioRequest `json:"requests"`
	Contract studio.Info     `json:"contract"`
	Response *studioResponse `json:"response,omitempty"`
}

func (studioImportData) studioSchema(strict bool) *jsonschema.Schema {
	return studioCommandSchema(studioImportData{}, strict)
}

type studioKept struct {
	Platform string `json:"platform"`
	Level    string `json:"level"`
}

type studioUpdateData struct {
	studioWrite
	Kept []studioKept `json:"kept_requirements,omitempty"`
	Note string       `json:"note,omitempty"`
}

func (studioUpdateData) studioSchema(strict bool) *jsonschema.Schema {
	return studioCommandSchema(studioUpdateData{}, strict)
}

type studioSetData struct {
	studioWrite
}

func (studioSetData) studioSchema(strict bool) *jsonschema.Schema {
	return studioCommandSchema(studioSetData{}, strict)
}

type studioRequirementsData struct {
	studioWrite
}

func (studioRequirementsData) studioSchema(strict bool) *jsonschema.Schema {
	return studioCommandSchema(studioRequirementsData{}, strict)
}

type studioMediaListData struct {
	GameID   string          `json:"game_id"`
	Media    any             `json:"media"`
	Contract studio.Info     `json:"contract"`
	Response *studioResponse `json:"response,omitempty"`
}

func (studioMediaListData) studioSchema(strict bool) *jsonschema.Schema {
	return studioCommandSchema(studioMediaListData{}, strict)
}

type studioMediaFile struct {
	File    string `json:"file"`
	MediaID string `json:"media_id,omitempty"`
	Status  string `json:"status"`
	SHA256  string `json:"sha256,omitempty"`
}

type studioMediaUploadData struct {
	studioWrite
	Files      []studioMediaFile   `json:"files"`
	Provenance []studio.Provenance `json:"provenance,omitempty"`
}

func (studioMediaUploadData) studioSchema(strict bool) *jsonschema.Schema {
	return studioCommandSchema(studioMediaUploadData{}, strict)
}

type studioMediaRemoveData struct {
	studioWrite
}

func (studioMediaRemoveData) studioSchema(strict bool) *jsonschema.Schema {
	return studioCommandSchema(studioMediaRemoveData{}, strict)
}

func studioCommandSchema(success any, strict bool) *jsonschema.Schema {
	body := reflectSchema(success, "studio-payload", strict)
	bareSchema(body)
	return &jsonschema.Schema{AnyOf: []*jsonschema.Schema{body, studioErrorSchema(strict)}}
}

func studioErrorSchema(strict bool) *jsonschema.Schema {
	contract := reflectSchema(studio.Info{}, "contract", true)
	bareSchema(contract)
	response := reflectSchema(studioResponse{}, "response", true)
	bareSchema(response)
	requests := reflectSchema(studioRequest{}, "request", true)
	bareSchema(requests)
	props := jsonschema.NewProperties()
	props.Set("contract", contract)
	props.Set("game_id", &jsonschema.Schema{Type: "string"})
	props.Set("requests", &jsonschema.Schema{Type: "array", Items: requests})
	props.Set("response", response)
	s := &jsonschema.Schema{
		Type:        "object",
		Properties:  props,
		Required:    []string{"contract"},
		Description: "Contract identity, and the API status when a request was answered before a success payload existed.",
	}
	if strict {
		s.AdditionalProperties = jsonschema.FalseSchema
	}
	return s
}

func bareSchema(s *jsonschema.Schema) {
	s.ID = ""
	s.Version = ""
	s.Title = ""
	s.Description = ""
	s.Definitions = nil
}
