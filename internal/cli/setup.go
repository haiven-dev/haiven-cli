package cli

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/haiven-dev/haiven-cli/internal/guidance"
	"github.com/haiven-dev/haiven-cli/internal/result"
	"github.com/haiven-dev/haiven-cli/internal/setup"
)

// setupProbeTimeout bounds the one `setup check --online` request.
const setupProbeTimeout = 15 * time.Second

// SetupStepInfo is one setup step with its status.
type SetupStepInfo struct {
	ID          string       `json:"id" jsonschema_description:"Stable step id; frozen like a code."`
	Title       string       `json:"title" jsonschema_description:"Prose; free to change."`
	Check       string       `json:"check" jsonschema_description:"What verifies the step: sdk-installed, config-valid, redirect-registered or first-connection."`
	Status      setup.Status `json:"status" jsonschema:"enum=done,enum=pending,enum=failed,enum=skipped"`
	Reason      setup.Reason `json:"reason,omitempty" jsonschema:"enum=offline,enum=config-invalid,enum=manual,enum=not-detectable" jsonschema_description:"Why a step is skipped or still pending: offline needs --online, config-invalid needs a valid config first, manual needs the game to run, not-detectable has no install location to read."`
	Detail      string       `json:"detail,omitempty" jsonschema_description:"What the check found, such as the installed SDK version."`
	Commands    []string     `json:"commands" jsonschema_description:"Commands that perform the step, with known placeholders filled in. {version} stays until --sdk-version is given or an installed SDK names it, and is never filled with a legacy release (legacy_versions in the embedded manifest)."`
	ConfigKeys  []string     `json:"config_keys" jsonschema_description:"Config keys the step sets."`
	DocsURL     string       `json:"docs_url"`
	GuidanceIDs []string     `json:"guidance_ids" jsonschema_description:"Error guidance for what most often goes wrong in this step."`
}

// SetupData is the data of `haiven setup` and `haiven setup check`.
type SetupData struct {
	Engine                  string          `json:"engine"`
	Environment             string          `json:"environment"`
	GuidanceDigest          string          `json:"guidance_digest" jsonschema_description:"sha256 digest of the error guidance and setup manifest this CLI embeds."`
	Project                 string          `json:"project" jsonschema_description:"The project directory, relative to the working directory, slash-separated."`
	CommandWorkingDirectory string          `json:"command_working_directory" jsonschema_description:"Run steps[].commands and next[] here. This path is relative to the invocation directory when possible and uses forward slashes."`
	ConfigFile              string          `json:"config_file" jsonschema_description:"The game config file read, relative to the working directory, slash-separated."`
	Online                  bool            `json:"online" jsonschema_description:"True when setup attempted the handoff-config request."`
	Steps                   []SetupStepInfo `json:"steps"`
}

type setupFlags struct {
	engine, environment, config, project, sdkVersion string
	online                                           bool
}

func runSetup(c *call)      { runSetupCommand(c, false) }
func runSetupCheck(c *call) { runSetupCommand(c, true) }

func runSetupCommand(c *call, strict bool) {
	var f setupFlags
	fs := c.flags()
	fs.StringVar(&f.engine, "engine", "", "")
	fs.StringVar(&f.environment, "environment", "", "")
	fs.StringVar(&f.config, "config", "", "")
	fs.StringVar(&f.project, "project", ".", "")
	fs.StringVar(&f.sdkVersion, "sdk-version", "", "")
	if strict {
		fs.BoolVar(&f.online, "online", false, "")
	}
	if _, ok := c.parse(fs, 0, 0); !ok {
		return
	}
	doc, err := guidance.Load()
	if err != nil {
		c.out.Fail(result.DiagInternalError, "embedded guidance: %v", err)
		return
	}
	if f.sdkVersion != "" && doc.IsLegacyVersion(f.sdkVersion) {
		c.out.Add(result.Diagnostic{Code: result.DiagInvalidFlag,
			Message: fmt.Sprintf("--sdk-version %q was released before the current download names, so the install commands would name files that do not exist", f.sdkVersion),
			Fix:     fmt.Sprintf("Use --sdk-version %s or newer, or omit it to keep {version} in the commands.", setup.MinimumSDKVersion)})
		return
	}
	if f.environment != "" {
		if env, ok := doc.Environment(f.environment); !ok || !env.Available {
			c.out.Fail(result.DiagInvalidFlag, "--environment %q is not accepted; download the config from Studio at https://haiven.gg; usage: %s", f.environment, c.cmd.usage)
			return
		}
	}
	project := filepath.Clean(c.abs(filepath.FromSlash(f.project)))
	if info, err := os.Stat(project); err != nil || !info.IsDir() {
		c.out.Fail(result.DiagInvalidFlag, "--project %q is not a directory; usage: %s", f.project, c.cmd.usage)
		return
	}
	opts := setup.Options{Engine: f.engine, Environment: f.environment, ProjectDir: project, Strict: strict, Online: f.online,
		HTTP: &http.Client{Transport: c.e.HTTP, Timeout: setupProbeTimeout}}
	if f.config != "" {
		opts.ConfigPath = filepath.Clean(c.abs(filepath.FromSlash(f.config)))
	}
	report := setup.Run(c.ctx, doc, opts)

	for _, d := range report.Diagnostics {
		if d.Path != "" {
			d.Path = relToCwd(c.e.Cwd, d.Path)
		}
		d.DocsURL = diagnosticDocs(doc, report, d)
		c.out.Add(d)
	}
	if report.Engine.ID == "" {
		return
	}

	projectPath := relToCwd(c.e.Cwd, project)
	data := SetupData{
		Engine:                  report.Engine.ID,
		Environment:             report.Environment,
		GuidanceDigest:          doc.Digest,
		Project:                 projectPath,
		CommandWorkingDirectory: projectPath,
		ConfigFile:              relToCwd(c.e.Cwd, report.ConfigPath),
		Online:                  report.ProbeAttempted,
		Steps:                   []SetupStepInfo{},
	}
	configWord := shellWord(relToCwd(project, report.ConfigPath))
	values := placeholders(doc, report, configWord, f.sdkVersion)
	for _, s := range report.Steps {
		info := SetupStepInfo{
			ID: s.ID, Title: s.Title, Check: s.Check, Status: s.Status, Reason: s.Reason, Detail: s.Detail,
			Commands:    []string{},
			ConfigKeys:  append([]string{}, s.ConfigKeys...),
			DocsURL:     doc.DocsURL(report.Environment, s.Docs),
			GuidanceIDs: append([]string{}, s.Guidance...),
		}
		for _, command := range s.Commands {
			info.Commands = append(info.Commands, fillCommand(command, values, f))
		}
		if len(c.out.Next) == 0 {
			if next := setupNext(s, info.Commands, values, f.online, c.out.Command); len(next) > 0 {
				c.out.Next = next
			}
		}
		data.Steps = append(data.Steps, info)
	}
	c.out.Data = data

	nextStep := firstOpenStep(data.Steps)
	c.human = func(w io.Writer) {
		fmt.Fprintln(w, report.Engine.Title)
		for _, s := range data.Steps {
			note := s.Detail
			if note == "" && s.Reason != "" {
				note = string(s.Reason)
			}
			fmt.Fprintln(w, strings.TrimRight(fmt.Sprintf("  %-8s %-28s %s", s.Status, s.ID, note), " "))
		}
		if nextStep == nil {
			fmt.Fprintln(w, "Next: nothing; every step that can be checked is done.")
			return
		}
		fmt.Fprintf(w, "Next: %s\n", nextAction(*nextStep, c.out.Diagnostics))
		if nextStep.DocsURL != "" {
			fmt.Fprintf(w, "  docs: %s\n", nextStep.DocsURL)
		}
		if data.CommandWorkingDirectory != "." && len(c.out.Next) > 0 {
			fmt.Fprintf(w, "  Run commands from %s\n", data.CommandWorkingDirectory)
		}
	}
}

// diagnosticDocs links a diagnostic to its guidance record's docs page, or
// else to the docs of the step it belongs to.
func diagnosticDocs(doc guidance.Document, report setup.Report, d result.Diagnostic) string {
	if record, ok := doc.Record(d.GuidanceID); ok {
		return doc.DocsURL(report.Environment, record.Docs)
	}
	check := map[result.DiagnosticCode]string{
		result.DiagSetupConfigMissing:         guidance.CheckConfigValid,
		result.DiagSetupConfigInvalid:         guidance.CheckConfigValid,
		result.DiagSetupSDKVersionUnsupported: guidance.CheckSDKInstalled,
	}[d.Code]
	for _, s := range report.Steps {
		if check != "" && s.Check == check {
			return doc.DocsURL(report.Environment, s.Docs)
		}
	}
	return ""
}

// placeholders expands the known manifest words in one pass, so text inside
// a config path is never interpreted as a second placeholder.
func placeholders(doc guidance.Document, report setup.Report, configWord, version string) *strings.Replacer {
	pairs := []string{"{environment}", shellWord(report.Environment), "{config_file}", configWord}
	if report.Config != nil && report.Config.IntegrationID != "" {
		pairs = append(pairs, "{integration_id}", shellWord(report.Config.IntegrationID))
	}
	if version == "" {
		for _, s := range report.Steps {
			if s.Check == guidance.CheckSDKInstalled && s.Status == setup.StatusDone && s.InstalledVersion != "" {
				version = s.InstalledVersion
			}
		}
	}
	// A legacy release's files carry other names; leave {version} unfilled
	// rather than print a download that does not exist.
	if version != "" && !doc.IsLegacyVersion(version) {
		pairs = append(pairs, "{version}", shellWord(version))
	}
	return strings.NewReplacer(pairs...)
}

// fillCommand fills placeholders for commands run from the project directory
// and carries explicit setup options through to nested setup commands.
func fillCommand(command string, values *strings.Replacer, flags setupFlags) string {
	if strings.HasPrefix(command, "haiven setup ") {
		if flags.environment != "" {
			command += " --environment {environment}"
		}
		if flags.sdkVersion != "" {
			command += " --sdk-version {version}"
		}
		if flags.config != "" && !strings.Contains(command, " --config ") {
			command += " --config {config_file}"
		}
	}
	return values.Replace(command)
}

var plainShellWord = regexp.MustCompile(`^[a-zA-Z0-9_./:+-]+$`)

// shellWord renders a literal for a POSIX shell, including when adjacent to
// a manifest word's prefix or suffix.
func shellWord(s string) string {
	if plainShellWord.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// setupNext returns the commands from an open step only when its full
// sequence is ready to run. After an online check, it skips another probe.
func setupNext(step setup.Step, commands []string, values *strings.Replacer, online bool, commandName string) []string {
	if step.Status != setup.StatusPending && step.Status != setup.StatusFailed {
		return nil
	}
	var next []string
	for i, command := range commands {
		if online && strings.HasPrefix(command, "haiven setup check") {
			continue
		}
		template := step.Commands[i]
		for _, placeholder := range []string{"{version}", "{integration_id}"} {
			if strings.Contains(template, placeholder) && values.Replace(placeholder) == placeholder {
				return []string{"haiven help " + commandName}
			}
		}
		next = append(next, command)
	}
	return next
}

func firstOpenStep(steps []SetupStepInfo) *SetupStepInfo {
	for i := range steps {
		if steps[i].Status == setup.StatusFailed {
			return &steps[i]
		}
	}
	for i := range steps {
		if steps[i].Status == setup.StatusPending {
			return &steps[i]
		}
	}
	return nil
}

// nextAction is the one sentence a person reads: the fix of the first
// problem in a failed step, otherwise the step's own title.
func nextAction(step SetupStepInfo, diagnostics []result.Diagnostic) string {
	if step.Status != setup.StatusFailed {
		return step.Title
	}
	fallback := ""
	for _, d := range diagnostics {
		if d.Fix == "" || d.Severity == result.SeverityInfo {
			continue
		}
		if diagnosticCheck(d.Code) == step.Check {
			return d.Fix
		}
		if fallback == "" {
			fallback = d.Fix
		}
	}
	if fallback != "" {
		return fallback
	}
	return step.Title
}

func diagnosticCheck(code result.DiagnosticCode) string {
	switch code {
	case result.DiagSetupSDKNotInstalled, result.DiagSetupSDKVersionUnsupported:
		return guidance.CheckSDKInstalled
	case result.DiagSetupConfigMissing, result.DiagSetupConfigInvalid, result.DiagSetupRedirectLocalhost, result.DiagSetupEnvironmentMismatch:
		return guidance.CheckConfigValid
	}
	return guidance.CheckRedirectRegistered
}
