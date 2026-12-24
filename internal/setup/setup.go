// Package setup walks the setup manifest's ordered steps for one engine and
// checks a game project against them: the SDK is installed, the game config
// is valid, and, online, the integration accepts the redirect. The steps,
// environments and guidance come from the embedded guidance document; this
// package only knows where each engine keeps its SDK and how to read the
// canonical config file.
package setup

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/haiven-dev/haiven-cli/internal/guidance"
	"github.com/haiven-dev/haiven-cli/internal/result"
)

// MinimumSDKVersion is the first SDK release that reads the canonical config
// (environment presets and error guidance). An older SDK ignores it.
const MinimumSDKVersion = "0.1.0-preview.2"

// Status is a step's status.
type Status string

// The closed step-status vocabulary.
const (
	StatusDone    Status = "done"
	StatusPending Status = "pending"
	StatusFailed  Status = "failed"
	StatusSkipped Status = "skipped"
)

// Reason says why a step was skipped or is still pending.
type Reason string

// The closed reason vocabulary.
const (
	// ReasonOffline: the check needs --online.
	ReasonOffline Reason = "offline"
	// ReasonConfigInvalid: the check needs a valid config first.
	ReasonConfigInvalid Reason = "config-invalid"
	// ReasonManual: only running the game can show it.
	ReasonManual Reason = "manual"
	// ReasonNotDetectable: the engine has no fixed install location to read.
	ReasonNotDetectable Reason = "not-detectable"
)

// Step is one manifest step with its status.
type Step struct {
	guidance.Step
	Status Status
	Reason Reason
	Detail string
	// InstalledVersion is the SDK version the sdk-installed check found,
	// when the install records one. Command placeholders read this, not
	// Detail: Detail is display text and can contain spaces.
	InstalledVersion string
}

// Config is the canonical game config.
type Config struct {
	Environment   string
	IntegrationID string
	RedirectURI   string
	AppID         string
	APIBaseURL    string
}

// Options selects what to check.
type Options struct {
	// Engine is a manifest engine id, or "" to detect it from ProjectDir.
	Engine string
	// Environment overrides the config's environment when not "".
	Environment string
	// ProjectDir is the absolute project directory.
	ProjectDir string
	// ConfigPath is the absolute config file, or "" for the engine's
	// config file in ProjectDir.
	ConfigPath string
	// Strict reports unmet steps as failures (setup check) rather than as
	// pending (setup).
	Strict bool
	// Online makes the one handoff-config request.
	Online bool
	// HTTP carries the online request.
	HTTP *http.Client
}

// Report is the outcome of walking the steps.
type Report struct {
	ProbeAttempted bool
	Engine         guidance.Engine
	Environment    string
	ConfigPath     string
	Config         *Config
	Steps          []Step
	Diagnostics    []result.Diagnostic
}

// Run walks the engine's steps. A nil Engine in the report (empty ID) means
// the engine could not be chosen; the diagnostics say why.
func Run(ctx context.Context, doc guidance.Document, o Options) Report {
	r := Report{}
	engineID := o.Engine
	if engineID == "" {
		engineID = DetectEngine(o.ProjectDir)
	}
	engine, ok := doc.Engine(engineID)
	if !ok {
		msg := fmt.Sprintf("engine %q is not one of: %s", engineID, strings.Join(doc.EngineIDs(), ", "))
		if engineID == "" {
			msg = fmt.Sprintf("no engine detected in the project; pass --engine with one of: %s", strings.Join(doc.EngineIDs(), ", "))
		}
		r.Diagnostics = append(r.Diagnostics, result.Diagnostic{Code: result.DiagSetupEngineUnknown, Severity: result.SeverityError, Message: msg, Path: o.ProjectDir, Fix: "Pass --engine " + strings.Join(doc.EngineIDs(), "|") + "."})
		return r
	}
	r.Engine = engine
	r.ConfigPath = o.ConfigPath
	if r.ConfigPath == "" {
		r.ConfigPath = filepath.Join(o.ProjectDir, filepath.FromSlash(engine.ConfigFile.Path))
	}

	cfg, configDiags, configFound := loadConfig(doc, engine, r.ConfigPath)
	r.Config = cfg
	r.Environment = o.Environment
	if r.Environment == "" && cfg != nil && cfg.Environment != "" {
		r.Environment = cfg.Environment
	}
	if r.Environment == "" {
		r.Environment = doc.Manifest.DefaultEnvironment
	}
	configValid := false
	if configFound && !hasError(configDiags) {
		configDiags = append(configDiags, validateConfig(doc, engine, *cfg, o.Environment)...)
		configValid = !hasError(configDiags)
		for i := range configDiags {
			if configDiags[i].Path == "" {
				configDiags[i].Path = r.ConfigPath
			}
		}
	}

	for _, s := range engine.Steps {
		step := Step{Step: s}
		switch s.Check {
		case guidance.CheckSDKInstalled:
			r.checkSDK(&step, engine, o)
		case guidance.CheckConfigValid:
			switch {
			case !configFound:
				r.unmet(&step, o, result.Diagnostic{Code: result.DiagSetupConfigMissing, Message: "the game config file does not exist", Path: r.ConfigPath, Fix: fmt.Sprintf("Download the %s config from Studio > SDK and save it as %s, or pass --config <file>.", engine.Title, engine.ConfigFile.Path)})
			case configValid:
				step.Status = StatusDone
				step.Detail = cfg.IntegrationID
				r.Diagnostics = append(r.Diagnostics, configDiags...)
			default:
				step.Status = StatusFailed
				r.Diagnostics = append(r.Diagnostics, configDiags...)
			}
		case guidance.CheckRedirectRegistered:
			switch {
			case !o.Online && o.Strict:
				step.Status, step.Reason = StatusSkipped, ReasonOffline
			case !o.Online:
				step.Status = StatusPending
			case !configValid:
				step.Status, step.Reason = StatusSkipped, ReasonConfigInvalid
			default:
				r.checkOnline(ctx, &step, doc, *cfg, o)
			}
		default:
			step.Status, step.Reason = StatusPending, ReasonManual
		}
		r.Steps = append(r.Steps, step)
	}
	for i := range r.Diagnostics {
		d := &r.Diagnostics[i]
		if d.Severity == "" {
			d.Severity = result.SeverityError
		}
		if !o.Strict && d.Severity == result.SeverityError {
			d.Severity = result.SeverityWarning
		}
		if d.GuidanceID == "" {
			d.GuidanceID = d.Code.GuidanceID()
		}
	}
	return r
}

// unmet records a step that is not done yet: a failure with its diagnostic
// for setup check, pending for setup.
func (r *Report) unmet(step *Step, o Options, d result.Diagnostic) {
	if !o.Strict {
		step.Status = StatusPending
		return
	}
	step.Status = StatusFailed
	r.Diagnostics = append(r.Diagnostics, d)
}

func (r *Report) checkSDK(step *Step, engine guidance.Engine, o Options) {
	found, detectable := FindSDK(engine.ID, o.ProjectDir)
	switch {
	case !detectable:
		step.Status, step.Reason = StatusSkipped, ReasonNotDetectable
	case found == nil:
		r.unmet(step, o, result.Diagnostic{Code: result.DiagSetupSDKNotInstalled, Message: fmt.Sprintf("the Haiven SDK is not installed (looked for %s)", strings.Join(sdkLocations[engine.ID], ", ")), Path: o.ProjectDir, Fix: fmt.Sprintf("Run the %s step: `haiven setup --engine %s` prints its commands.", step.ID, engine.ID)})
	default:
		step.Detail = found.Package
		step.InstalledVersion = found.Version
		if found.Version != "" {
			step.Detail += " " + found.Version
		}
		if found.Version != "" && compareVersions(found.Version, MinimumSDKVersion) < 0 {
			step.Status = StatusFailed
			r.Diagnostics = append(r.Diagnostics, result.Diagnostic{Code: result.DiagSetupSDKVersionUnsupported, Message: fmt.Sprintf("%s %s is older than %s, the first release that reads %s", found.Package, found.Version, MinimumSDKVersion, engine.ConfigFile.Path), Path: found.Path, Fix: fmt.Sprintf("Install SDK %s or newer with the %s step.", MinimumSDKVersion, step.ID)})
			return
		}
		step.Status = StatusDone
	}
}

// validateConfig checks the decoded config offline: required keys, the
// environment, the redirect shape and the URLs against the environment.
func validateConfig(doc guidance.Document, engine guidance.Engine, cfg Config, flagEnvironment string) []result.Diagnostic {
	var diags []result.Diagnostic
	add := func(d result.Diagnostic) {
		if d.Severity == "" {
			d.Severity = result.SeverityError
		}
		diags = append(diags, d)
	}
	invalid := func(guidanceID, fix, format string, args ...any) {
		add(result.Diagnostic{Code: result.DiagSetupConfigInvalid, Message: fmt.Sprintf(format, args...), Fix: fix, GuidanceID: guidanceID})
	}
	const studioConfigFix = "Download the config again from Studio at https://haiven.gg and do not change it."

	environment := cfg.Environment
	switch env, ok := doc.Environment(environment); {
	case environment == "":
		invalid("config.environment-unknown", studioConfigFix, "environment is missing")
	case !ok:
		invalid("config.environment-unknown", studioConfigFix, "environment %q is not one of the values Studio wrote", environment)
	case !env.Available:
		invalid("config.environment-not-available", studioConfigFix, "environment %q is not available yet", environment)
	}
	if flagEnvironment != "" && environment != "" && flagEnvironment != environment {
		add(result.Diagnostic{Code: result.DiagSetupEnvironmentMismatch, Message: "--environment does not match the config downloaded from Studio at https://haiven.gg", Fix: "Use that downloaded config, or omit --environment."})
	}
	if cfg.IntegrationID == "" {
		invalid("config.integration-id-missing", "Copy the integration id from Studio > SDK into integration_id.", "integration_id is missing")
	}
	diags = append(diags, validateRedirect(engine, cfg.RedirectURI)...)
	if cfg.APIBaseURL != "" {
		diags = append(diags, validateBaseURL(doc, cfg)...)
	}
	for i := range diags {
		if diags[i].Severity == "" {
			diags[i].Severity = result.SeverityError
		}
	}
	return diags
}

// validateRedirect requires a redirect and, for an engine whose sign-in lands
// on a loopback receiver, a literal loopback address. A browser may resolve
// localhost onto the other address family, so Haiven matches it only byte
// for byte; the JS SDK signs in on the page's own origin and is exempt.
func validateRedirect(engine guidance.Engine, redirect string) []result.Diagnostic {
	if redirect == "" {
		fix := "Set redirect_uri to the redirect registered on the integration in Studio > SDK > Sign-in."
		if engine.DefaultRedirect != "" {
			fix = fmt.Sprintf("Set redirect_uri to %s and register the same value in Studio > SDK > Sign-in.", engine.DefaultRedirect)
		}
		return []result.Diagnostic{{Code: result.DiagSetupConfigInvalid, Severity: result.SeverityError, Message: "redirect_uri is missing", Fix: fix}}
	}
	u, err := url.Parse(redirect)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return []result.Diagnostic{{Code: result.DiagSetupConfigInvalid, Severity: result.SeverityError, Message: fmt.Sprintf("redirect_uri %q is not an absolute URL", redirect), Fix: "Set redirect_uri to the full redirect registered in Studio, including the scheme."}}
	}
	if engine.ID == "js" {
		return nil
	}
	host := strings.ToLower(u.Hostname())
	if host == "127.0.0.1" || host == "::1" {
		return nil
	}
	dnsName := strings.TrimSuffix(host, ".")
	isLocalhost := dnsName == "localhost" || strings.HasSuffix(dnsName, ".localhost")
	if !isLocalhost && engine.DefaultRedirect == "" {
		// A desktop .NET or C++ host may use a non-loopback redirect.
		return nil
	}
	suggestion := engine.DefaultRedirect
	if isLocalhost {
		literal := *u
		literal.Host = "127.0.0.1"
		if port := u.Port(); port != "" {
			literal.Host += ":" + port
		}
		suggestion = literal.String()
	}
	return []result.Diagnostic{{
		Code:     result.DiagSetupRedirectLocalhost,
		Severity: result.SeverityError,
		Message:  fmt.Sprintf("redirect_uri %q is not a literal loopback address", redirect),
		Fix:      fmt.Sprintf("Use %s as redirect_uri, and register the same value in Studio > SDK > Sign-in.", suggestion),
	}}
}

// validateBaseURL checks an api_base_url override: an absolute https REST
// root ending in /v0 without credentials, a query or a fragment. Another
// Haiven environment's host is an error; any other host is a mirror, a warning.
func validateBaseURL(doc guidance.Document, cfg Config) []result.Diagnostic {
	u, err := url.Parse(cfg.APIBaseURL)
	if err != nil || u.Scheme != "https" || strings.TrimSuffix(u.Hostname(), ".") == "" || u.User != nil ||
		!validHTTPSPort(u.Port()) || strings.TrimSuffix(u.EscapedPath(), "/") != "/v0" || strings.ContainsAny(cfg.APIBaseURL, "?#") {
		return []result.Diagnostic{{Code: result.DiagSetupConfigInvalid, Severity: result.SeverityError, GuidanceID: "config.base-url-invalid", Message: "api_base_url must be an absolute https URL ending in /v0 without credentials, a query or a fragment", Fix: "Remove api_base_url so the Studio config selects the URLs, or set it to https://haiven.gg/v0."}}
	}
	host := strings.TrimSuffix(u.Hostname(), ".")
	env, ok := doc.Environment(cfg.Environment)
	if !ok || !env.Available || strings.EqualFold(host, strings.TrimSuffix(env.Host, ".")) {
		return nil
	}
	for _, other := range doc.Manifest.Environments {
		if other.Available && strings.EqualFold(host, strings.TrimSuffix(other.Host, ".")) {
			return []result.Diagnostic{{Code: result.DiagSetupEnvironmentMismatch, Severity: result.SeverityError, Message: fmt.Sprintf("api_base_url (%s) does not match the site the rest of the config selects", u.Host), Fix: "Remove api_base_url unless the game calls Haiven through a mirror or proxy."}}
		}
	}
	return []result.Diagnostic{{Code: result.DiagSetupEnvironmentMismatch, Severity: result.SeverityWarning, Message: fmt.Sprintf("api_base_url (%s) does not match the site the rest of the config selects", u.Host), Fix: "Remove api_base_url unless the game calls Haiven through a mirror or proxy."}}
}

func validHTTPSPort(port string) bool {
	if port == "" {
		return true
	}
	n, err := strconv.ParseUint(port, 10, 16)
	return err == nil && n != 0
}

// RESTRoot is the REST root the game will call: the override, else the
// environment preset.
func RESTRoot(doc guidance.Document, cfg Config) string {
	if cfg.APIBaseURL != "" {
		return strings.TrimSuffix(cfg.APIBaseURL, "/")
	}
	env, _ := doc.Environment(cfg.Environment)
	return env.REST
}

func hasError(diags []result.Diagnostic) bool {
	for _, d := range diags {
		if d.Severity == "" || d.Severity == result.SeverityError {
			return true
		}
	}
	return false
}
