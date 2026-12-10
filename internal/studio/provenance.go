package studio

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

// ProvenanceSchema is the schema value of one provenance line.
const ProvenanceSchema = "haiven.dev/studio-provenance/v1"

// Now is the clock for provenance recorded_at. Tests replace it.
var Now = func() time.Time { return time.Now().UTC() }

// Provenance is one JSON line in provenance.jsonl.
type Provenance struct {
	Schema        string `json:"schema"`
	RecordedAt    string `json:"recorded_at"`
	GameID        string `json:"game_id"`
	MediaKind     string `json:"media_kind"`
	MediaID       string `json:"media_id"`
	Status        string `json:"status"`
	File          string `json:"file"`
	SHA256        string `json:"sha256"`
	Source        string `json:"source"`
	SourceRef     string `json:"source_ref"`
	ConsentRecord string `json:"consent_record"`
	KeyID         string `json:"key_id"`
}

// NewProvenance fills the schema and the clock.
func NewProvenance(gameID, kind, mediaID, status, file, sum, source, sourceRef, consent, keyID string) Provenance {
	if source == "" {
		source = "developer_disk"
	}
	if sourceRef == "" {
		sourceRef = file
	}
	return Provenance{
		Schema:        ProvenanceSchema,
		RecordedAt:    Now().UTC().Format(time.RFC3339),
		GameID:        gameID,
		MediaKind:     kind,
		MediaID:       mediaID,
		Status:        status,
		File:          file,
		SHA256:        sum,
		Source:        source,
		SourceRef:     sourceRef,
		ConsentRecord: consent,
		KeyID:         keyID,
	}
}

// LoadProvenance reads a JSON Lines file. A missing file is an empty list.
func LoadProvenance(path string) ([]Provenance, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var out []Provenance
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 2<<20)
	line := 0
	for sc.Scan() {
		line++
		text := bytes.TrimSpace(sc.Bytes())
		if len(text) == 0 {
			continue
		}
		var row Provenance
		if err := json.Unmarshal(text, &row); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, line, err)
		}
		out = append(out, row)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// Latest returns the last record for a game, kind and SHA-256.
func Latest(rows []Provenance, gameID, kind, sum string) (Provenance, bool) {
	var found Provenance
	ok := false
	for _, row := range rows {
		if row.GameID == gameID && row.MediaKind == kind && row.SHA256 == sum {
			found = row
			ok = true
		}
	}
	return found, ok
}

// Append writes one JSON line. The key secret is not part of the record.
func (p Provenance) Append(path string) error {
	raw, err := Marshal(p)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(append(raw, '\n')); err != nil {
		return err
	}
	return nil
}
