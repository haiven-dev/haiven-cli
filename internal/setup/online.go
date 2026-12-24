package setup

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/haiven-dev/haiven-cli/internal/guidance"
	"github.com/haiven-dev/haiven-cli/internal/result"
)

// The online check is one fixed, public, credential-free GET: the handoff
// entry validation a game's sign-in starts with. It asks for redirect
// completion, so the API checks the integration, its environment and the
// exact redirect registration. The state and PKCE challenge are fixed
// placeholders: the call creates nothing, and no sign-in can use them.
const (
	// HandoffConfigPath is joined to the REST root.
	HandoffConfigPath = "/auth/handoff/config"
	// ProbeState is the dummy state; the API requires 16 to 512 bytes.
	ProbeState    = "haiven-setup-check-probe"
	probeVerifier = "haiven-setup-check-probe-verifier-not-for-sign-in"
	redirectMode  = "redirect"
	// maxProbeBody bounds the response the check reads.
	maxProbeBody = 64 << 10
)

// ProbeChallenge is the S256 challenge of a fixed verifier.
var ProbeChallenge = func() string {
	sum := sha256.Sum256([]byte(probeVerifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}()

// ProbeURL is the exact request URL the online check sends.
func ProbeURL(restRoot string, cfg Config) string {
	q := url.Values{}
	q.Set("integration_id", cfg.IntegrationID)
	q.Set("completion", redirectMode)
	q.Set("redirect_uri", cfg.RedirectURI)
	q.Set("state", ProbeState)
	q.Set("code_challenge", ProbeChallenge)
	q.Set("code_challenge_method", "S256")
	return restRoot + HandoffConfigPath + "?" + q.Encode()
}

// refusal is the API's error body: a code, and with newer servers a reason
// naming which of the code's causes applied.
type refusal struct {
	Code    string `json:"code"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

// handoffEntry is the part of the success response that confirms this probe.
type handoffEntry struct {
	IntegrationID string `json:"integrationId"`
	Completion    string `json:"completion"`
	RedirectURI   string `json:"redirectUri"`
}

// reasonDiagnostics maps a handoff refusal reason to the setup diagnostic
// that names its fix. Any other refusal is reported as api-http-error with
// the guidance for its code.
var reasonDiagnostics = map[string]result.DiagnosticCode{
	"redirect_not_allowed":         result.DiagSetupRedirectNotRegistered,
	"redirect_uris_not_configured": result.DiagSetupRedirectNotRegistered,
	"integration_unknown":          result.DiagSetupIntegrationUnknown,
	"environment_mismatch":         result.DiagSetupEnvironmentMismatch,
}

func (r *Report) checkOnline(ctx context.Context, step *Step, doc guidance.Document, cfg Config, o Options) {
	// Use the supplied transport and timeout without inheriting a cookie jar
	// or following redirects to a response from a different endpoint.
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if o.HTTP != nil {
		client.Transport = o.HTTP.Transport
		client.Timeout = o.HTTP.Timeout
	}
	target := ProbeURL(RESTRoot(doc, cfg), cfg)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err == nil {
		req.Header.Set("Accept", "application/json")
	}
	var resp *http.Response
	if err == nil {
		r.ProbeAttempted = true
		resp, err = client.Do(req)
	}
	if err != nil {
		step.Status = StatusFailed
		r.Diagnostics = append(r.Diagnostics, result.Diagnostic{Code: result.DiagAPIUnreachable, Message: fmt.Sprintf("GET %s%s: %v", RESTRoot(doc, cfg), HandoffConfigPath, unwrapURLError(err)), Fix: "Check network access and the environment; retry `haiven setup check --online`."})
		return
	}
	defer func() { _ = resp.Body.Close() }()
	body, bodyErr := io.ReadAll(io.LimitReader(resp.Body, maxProbeBody+1))
	if resp.StatusCode >= 200 && resp.StatusCode < 400 {
		var entry handoffEntry
		if resp.StatusCode == http.StatusOK && bodyErr == nil && len(body) <= maxProbeBody &&
			json.Unmarshal(body, &entry) == nil && entry.IntegrationID == cfg.IntegrationID &&
			entry.Completion == redirectMode && entry.RedirectURI == cfg.RedirectURI {
			step.Status = StatusDone
			step.Detail = "the integration accepts " + cfg.RedirectURI
			return
		}
		step.Status = StatusFailed
		step.Detail = fmt.Sprintf("HTTP %d without a matching handoff entry", resp.StatusCode)
		r.Diagnostics = append(r.Diagnostics, result.Diagnostic{
			Code:    result.DiagAPIHTTPError,
			Message: "The handoff endpoint returned " + step.Detail + ".",
			Fix:     "Check that api_base_url points to the Haiven REST endpoint and that your proxy returns its response directly.",
		})
		return
	}

	var refused refusal
	_ = json.Unmarshal(body, &refused)
	guidanceID := doc.Lookup("http-status", strconv.Itoa(resp.StatusCode), "")
	if refused.Code != "" {
		guidanceID = doc.Lookup("rest", refused.Code, refused.Reason)
	}
	code := result.DiagAPIHTTPError
	if mapped, ok := reasonDiagnostics[refused.Reason]; ok {
		code = mapped
	}
	what := fmt.Sprintf("HTTP %d", resp.StatusCode)
	if refused.Code != "" {
		what += " " + refused.Code
	}
	if refused.Reason != "" {
		what += " (" + refused.Reason + ")"
	}
	fix := ""
	if record, ok := doc.Record(guidanceID); ok {
		fix = record.NextStep
	}
	step.Status = StatusFailed
	step.Detail = what
	r.Diagnostics = append(r.Diagnostics, result.Diagnostic{
		Code:       code,
		Message:    fmt.Sprintf("Haiven refused integration %s with redirect %s: %s", cfg.IntegrationID, cfg.RedirectURI, what),
		Fix:        fix,
		GuidanceID: guidanceID,
	})
}

func unwrapURLError(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		return u.Err
	}
	return err
}
