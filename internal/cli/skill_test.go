package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStudioSkillUploadOverHTTP(t *testing.T) {
	app := "/v0/studios/" + studioID + "/apps/" + appID
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/upload" {
			body, err := io.ReadAll(r.Body)
			if err != nil || r.Method != http.MethodPut || string(body) != pngFile ||
				r.Header.Get("Authorization") != "" || r.Header.Get("Content-Type") != "image/png" ||
				r.Header.Get("Content-Disposition") != "inline" {
				t.Errorf("incorrect presigned PUT: %s %v, body %q, error %v", r.Method, r.Header, body, err)
				w.WriteHeader(http.StatusBadRequest)
			}
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+studioTestKey {
			t.Error("Studio request lacked authorization")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		writeResponse := func(body string) {
			if _, err := io.WriteString(w, body); err != nil {
				t.Errorf("write response: %v", err)
			}
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /v0/studios/keys/self":
			writeResponse(boundSelf())
		case "GET " + app + "/media":
			writeResponse("{}")
		case "POST " + app + "/media":
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != `{"screenshots":[{"fileExt":"png","contentType":"image/png","displayOrder":7}]}` {
				t.Errorf("incorrect start request: %s, %v", body, err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			writeResponse(`{"media":{"screenshots":[{"id":"` + removeMediaID + `","displayOrder":7,"contentType":"image/png","contentDisposition":"inline","presignedUrl":"http://` + r.Host + `/upload"}]}}`)
		case "POST " + app + "/media/complete":
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != `{"mediaIds":["`+removeMediaID+`"]}` {
				t.Errorf("incorrect completion request: %s, %v", body, err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "shot.png"), []byte(pngFile), 0o644); err != nil {
		t.Fatal(err)
	}
	got := runAt(root, []string{"studio", "media", "upload", "--kind", "screenshot", "--display-order", "7",
		"--base-url", server.URL + "/v0", "--yes", "--json", "shot.png"}, studioEnv(), nil)
	if got.exit != 0 || !strings.Contains(got.stdout, `"status": "uploaded"`) || strings.Contains(got.stdout, "/upload") {
		t.Fatalf("exit %d, stdout %s", got.exit, got.stdout)
	}
}
