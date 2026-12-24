package setup

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/haiven-dev/haiven-cli/internal/guidance"
	"github.com/haiven-dev/haiven-cli/internal/result"
)

// formatFor picks how to read a config file: the engine's own format for
// its own file, otherwise by extension, so --config also accepts another
// engine's file (a haiven.json next to a Godot project, for example). An
// .ini or .cfg file is read with the section the manifest gives that format.
func formatFor(doc guidance.Document, engine guidance.Engine, path string) guidance.ConfigFile {
	own := engine.ConfigFile
	if strings.EqualFold(filepath.Base(path), filepath.Base(own.Path)) {
		return own
	}
	format := map[string]string{".json": guidance.FormatJSON, ".ini": guidance.FormatINI, ".cfg": guidance.FormatGodotCfg}[strings.ToLower(filepath.Ext(path))]
	for _, other := range doc.Manifest.Engines {
		if format != "" && other.ConfigFile.Format == format {
			return other.ConfigFile
		}
	}
	return own
}

// keys maps each canonical key to its Config field.
func (c *Config) keys() map[string]*string {
	return map[string]*string{
		"environment":    &c.Environment,
		"integration_id": &c.IntegrationID,
		"redirect_uri":   &c.RedirectURI,
		"app_id":         &c.AppID,
		"api_base_url":   &c.APIBaseURL,
	}
}

// loadConfig reads the config file in its format. found is false when the
// file does not exist; a file that exists but cannot be read is found with
// error diagnostics, and unknown keys are warnings.
func loadConfig(doc guidance.Document, engine guidance.Engine, path string) (*Config, []result.Diagnostic, bool) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, false
	}
	format := formatFor(doc, engine, path)
	invalid := func(format string, args ...any) []result.Diagnostic {
		return []result.Diagnostic{{Code: result.DiagSetupConfigInvalid, Severity: result.SeverityError, Message: fmt.Sprintf(format, args...), Path: path, Fix: "Download the config again from Studio > SDK, or fix the key named in the message."}}
	}
	if err != nil {
		return nil, invalid("reading %s: %v", filepath.Base(path), err), true
	}
	var values map[string]string
	switch format.Format {
	case guidance.FormatJSON:
		var fields map[string]any
		if err := json.Unmarshal(raw, &fields); err != nil {
			return nil, invalid("%s is not a JSON object: %v", filepath.Base(path), err), true
		}
		values = map[string]string{}
		for key, value := range fields {
			text, ok := value.(string)
			if !ok {
				return nil, invalid("%s must be a string", key), true
			}
			values[key] = text
		}
	default:
		var ok bool
		values, ok = readSection(raw, format.Section)
		if !ok {
			return nil, invalid("%s has no [%s] section", filepath.Base(path), format.Section), true
		}
	}

	cfg := &Config{}
	targets := cfg.keys()
	var diags []result.Diagnostic
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		target, known := targets[key]
		if !known {
			diags = append(diags, result.Diagnostic{Code: result.DiagSetupConfigInvalid, Severity: result.SeverityWarning, Message: fmt.Sprintf("%s: unknown key, ignored", key), Path: path, Fix: "Remove the key; the config keys are environment, integration_id, redirect_uri, app_id and api_base_url."})
			continue
		}
		*target = strings.TrimSpace(values[key])
	}
	return cfg, diags, true
}

// readSection returns the key="value" lines of one [section] of an Unreal
// ini or Godot cfg file. ok is false when the section is absent. Comments
// start with ; or #. A quoted value is unquoted; any other value is kept as
// written, so a Godot string without quotes still reads.
func readSection(raw []byte, section string) (map[string]string, bool) {
	values := map[string]string{}
	found, inside := false, false
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			inside = strings.TrimSpace(line[1:len(line)-1]) == section
			found = found || inside
			continue
		}
		if !inside {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		if unquoted, err := strconv.Unquote(value); err == nil {
			value = unquoted
		}
		values[strings.TrimSpace(key)] = value
	}
	return values, found
}
