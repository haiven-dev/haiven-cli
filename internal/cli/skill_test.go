package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/haiven-dev/haiven-cli/internal/studio"
)

// TestSkillScripts runs every upload script against a local server. media_put
// is a raw S3 PUT, so that URL is not checked against the upload description.
func TestSkillScripts(t *testing.T) {
	bin, prefix := pythonCommand(t)
	dir, err := filepath.Abs(filepath.Join("..", "..", "skills", "haiven-studio-upload", "scripts"))
	if err != nil {
		t.Fatal(err)
	}
	png := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(png, []byte(pngFile), 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(pngFile))
	hexSum := hex.EncodeToString(sum[:])
	var srv *skillServer
	httpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		srv.serve(t, w, r)
	}))
	defer httpSrv.Close()
	srv = &skillServer{}
	base := httpSrv.URL + "/v0"
	game := []string{"--studio", studioID, "--game", appID}
	okBody := []byte(`{"ok":true}`)
	cases := []struct {
		script string
		args   []string
		status int
		body   []byte
		auth   string
		put    bool
	}{
		{script: "whoami.py", status: 200, body: okBody, auth: "bearer"},
		{script: "steam_import.py", args: []string{"--steam-id", "1234560"}, status: 200, body: okBody, auth: "bearer"},
		{script: "game_create.py", args: []string{"--studio", studioID, "--name", "Star Drift", "--apply"}, status: 200, body: okBody, auth: "bearer"},
		{script: "game_get.py", args: game, status: 200, body: okBody, auth: "bearer"},
		{script: "game_set_name.py", args: append(append([]string{}, game...), "--value", "Star Drift", "--apply"), status: 200, body: okBody, auth: "bearer"},
		{script: "game_set_publishers.py", args: append(append([]string{}, game...), "--value", "A", "--value", "B", "--apply"), status: 200, body: okBody, auth: "bearer"},
		{script: "game_set_short_description.py", args: append(append([]string{}, game...), "--value", "A roguelike in orbit.", "--apply"), status: 200, body: okBody, auth: "bearer"},
		{script: "game_set_long_description.py", args: append(append([]string{}, game...), "--value", "Drift.", "--apply"), status: 200, body: okBody, auth: "bearer"},
		{script: "tags_catalog.py", status: 200, body: okBody, auth: "none"},
		{script: "tags_list.py", args: game, status: 200, body: okBody, auth: "bearer"},
		{script: "tags_add.py", args: append(append([]string{}, game...), "--tag", actionTag, "--apply"), status: 200, body: okBody, auth: "bearer"},
		{script: "tags_remove.py", args: append(append([]string{}, game...), "--tag", actionTag, "--apply"), status: 200, body: okBody, auth: "bearer"},
		{script: "links_list.py", args: game, status: 200, body: okBody, auth: "bearer"},
		{script: "links_add.py", args: append(append([]string{}, game...), "--type", "website", "--link", "https://stardrift.example", "--apply"), status: 200, body: okBody, auth: "bearer"},
		{script: "links_update.py", args: append(append([]string{}, game...), "--id", websiteLink, "--type", "website", "--link", "https://stardrift.example", "--apply"), status: 200, body: okBody, auth: "bearer"},
		{script: "links_remove.py", args: append(append([]string{}, game...), "--id", websiteLink, "--apply"), status: 200, body: okBody, auth: "bearer"},
		{script: "requirements_list.py", args: game, status: 200, body: okBody, auth: "bearer"},
		{script: "requirements_set.py", args: append(append([]string{}, game...), "--platform", "windows", "--level", "minimum", "--os", "Windows 10", "--apply"), status: 200, body: okBody, auth: "bearer"},
		{script: "media_list.py", args: game, status: 200, body: okBody, auth: "bearer"},
		{script: "media_start.py", args: append(append([]string{}, game...), "--kind", "screenshot", "--file", png, "--display-order", "0", "--apply"), status: 200, body: okBody, auth: "bearer"},
		{script: "media_put.py", args: []string{"--url", httpSrv.URL + "/s3/object", "--file", png, "--apply"}, status: 200, body: []byte("put-ok"), auth: "none", put: true},
		{script: "media_parts.py", args: append(append([]string{}, game...), "--media-id", removeMediaID, "--upload-id", "up-1", "--part", "1", "--apply"), status: 200, body: okBody, auth: "bearer"},
		{script: "media_complete.py", args: append(append([]string{}, game...), "--kind", "screenshot", "--file", "press/shot.png", "--sha256", hexSum, "--key-id", keyID, "--media-id", removeMediaID, "--apply"), status: 204, body: nil, auth: "bearer"},
		{script: "media_remove.py", args: append(append([]string{}, game...), "--media-id", removeMediaID, "--apply"), status: 200, body: okBody, auth: "bearer"},
	}
	for _, tc := range cases {
		t.Run(tc.script, func(t *testing.T) {
			work := t.TempDir()
			srv.reset(tc.status, tc.body)
			got := runScript(t, bin, prefix, dir, work, base, tc.args, tc.script)
			if tc.status >= 200 && tc.status < 300 && got.exit != 0 {
				t.Fatalf("exit %d stderr %s stdout %q", got.exit, got.stderr, got.stdout)
			}
			if tc.status >= 300 && got.exit == 0 {
				t.Fatalf("error status exited 0: %s", got.stdout)
			}
			if got.stdout != string(tc.body) {
				t.Fatalf("stdout %q want %q", got.stdout, tc.body)
			}
			if strings.Contains(got.stdout, studioTestKey) || strings.Contains(got.stderr, studioTestKey) {
				t.Fatal("key was printed")
			}
			if srv.calls != 1 {
				t.Fatalf("calls %d", srv.calls)
			}
			if tc.auth == "none" && srv.auth != "" {
				t.Fatalf("auth %q", srv.auth)
			}
			if tc.auth == "bearer" && srv.auth != "Bearer "+studioTestKey {
				t.Fatalf("auth %q", srv.auth)
			}
			if srv.agent != "haiven-studio-upload" {
				t.Fatalf("user agent %q", srv.agent)
			}
			if tc.put {
				if srv.method != http.MethodPut || srv.path != "/s3/object" || srv.rawBody != pngFile {
					t.Fatalf("put %s %s body %q", srv.method, srv.path, srv.rawBody)
				}
				return
			}
			if tc.script == "media_start.py" && !strings.Contains(got.stderr, "sha256 "+hexSum) {
				t.Fatalf("stderr %s", got.stderr)
			}
			if tc.script == "media_complete.py" {
				raw, err := os.ReadFile(filepath.Join(work, "provenance.jsonl"))
				if err != nil || !strings.Contains(string(raw), `"status":"uploaded"`) || strings.Contains(string(raw), studioTestKey) {
					t.Fatalf("provenance %q %v", raw, err)
				}
			}
		})
	}

	t.Run("preview sends nothing", func(t *testing.T) {
		srv.reset(200, okBody)
		got := runScript(t, bin, prefix, dir, t.TempDir(), base, []string{"--studio", studioID, "--name", "Star Drift"}, "game_create.py")
		if got.exit != 0 || srv.calls != 0 || strings.Contains(got.stdout, studioTestKey) || !strings.Contains(got.stdout, "POST ") {
			t.Fatalf("exit %d calls %d stdout %s", got.exit, srv.calls, got.stdout)
		}
	})
	t.Run("usage exits 1", func(t *testing.T) {
		got := runScript(t, bin, prefix, dir, t.TempDir(), base, []string{"--bogus"}, "whoami.py")
		if got.exit != 1 {
			t.Fatalf("exit %d stderr %s", got.exit, got.stderr)
		}
	})
	t.Run("http error prints the body", func(t *testing.T) {
		body := []byte(`{"code":"unauthorized"}`)
		srv.reset(401, body)
		got := runScript(t, bin, prefix, dir, t.TempDir(), base, nil, "whoami.py")
		if got.exit != 1 || got.stdout != string(body) {
			t.Fatalf("exit %d stdout %q", got.exit, got.stdout)
		}
	})
}

type skillRun struct {
	exit           int
	stdout, stderr string
}

type skillServer struct {
	status  int
	body    []byte
	calls   int
	method  string
	path    string
	auth    string
	agent   string
	rawBody string
}

func (s *skillServer) reset(status int, body []byte) {
	*s = skillServer{status: status, body: body}
}

func (s *skillServer) serve(t *testing.T, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		t.Error(err)
	}
	s.calls++
	s.method = r.Method
	s.path = r.URL.Path
	s.auth = r.Header.Get("Authorization")
	s.agent = r.Header.Get("User-Agent")
	s.rawBody = string(raw)
	if !strings.HasPrefix(r.URL.Path, "/s3/") {
		path := strings.TrimPrefix(r.URL.Path, "/v0")
		if err := studio.ValidateRequest(r.Method, path, r.URL.Query(), raw); err != nil {
			t.Errorf("%s %s: %v body %s", r.Method, path, err, raw)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	w.WriteHeader(s.status)
	_, _ = w.Write(s.body)
}

func runScript(t *testing.T, bin string, prefix []string, dir, work, base string, args []string, script string) skillRun {
	t.Helper()
	cmdArgs := append(append([]string{}, prefix...), filepath.Join(dir, script))
	cmdArgs = append(cmdArgs, args...)
	cmd := exec.Command(bin, cmdArgs...)
	cmd.Dir = work
	cmd.Env = scriptEnv(map[string]string{
		"HAIVEN_API_URL":    base,
		"HAIVEN_STUDIO_KEY": studioTestKey,
	})
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	exit := 0
	if err != nil {
		var ee *exec.ExitError
		if errorsAs(err, &ee) {
			exit = ee.ExitCode()
		} else {
			t.Fatal(err)
		}
	}
	return skillRun{exit: exit, stdout: stdout.String(), stderr: stderr.String()}
}

func scriptEnv(extra map[string]string) []string {
	var out []string
	for _, kv := range os.Environ() {
		name := kv
		if i := strings.IndexByte(kv, '='); i >= 0 {
			name = kv[:i]
		}
		if strings.HasPrefix(strings.ToUpper(name), "HAIVEN_") {
			continue
		}
		out = append(out, kv)
	}
	for k, v := range extra {
		out = append(out, k+"="+v)
	}
	return append(out, "NO_PROXY=*", "no_proxy=*")
}

func pythonCommand(t *testing.T) (string, []string) {
	t.Helper()
	candidates := []struct {
		bin    string
		prefix []string
	}{
		{"python", nil},
		{"python3", nil},
		{"py", []string{"-3"}},
	}
	var tried []string
	for _, c := range candidates {
		bin, err := exec.LookPath(c.bin)
		if err != nil {
			tried = append(tried, c.bin)
			continue
		}
		args := append(append([]string{}, c.prefix...), "-c", "import sys; raise SystemExit(0 if sys.version_info>=(3,9) else 1)")
		if exec.Command(bin, args...).Run() == nil {
			return bin, c.prefix
		}
		tried = append(tried, c.bin+" is older than 3.9")
	}
	t.Fatalf("python 3.9+ is required (python, python3, or py -3); tried %s", strings.Join(tried, ", "))
	return "", nil
}

func errorsAs(err error, target **exec.ExitError) bool {
	return errors.As(err, target)
}
