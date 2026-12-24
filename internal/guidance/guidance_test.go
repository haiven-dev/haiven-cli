package guidance

import (
	"errors"
	"testing"
)

func TestEmbeddedDocumentMatchesItsDigest(t *testing.T) {
	document, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if document.Digest != EmbeddedDigest {
		t.Fatalf("digest %s, want %s", document.Digest, EmbeddedDigest)
	}
	if len(document.Onboarding) == 0 {
		t.Fatal("no onboarding manifest")
	}
}

func TestEveryMappingAndTheFallbackHaveAnActiveRecord(t *testing.T) {
	document, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{document.Errors.Fallback}
	for _, mapping := range document.Errors.Map {
		ids = append(ids, mapping.Guidance)
	}
	for _, id := range ids {
		record, ok := document.Record(id)
		if !ok || record.Tombstone != nil {
			t.Errorf("guidance %q has no active record", id)
			continue
		}
		if record.NextStep == "" || record.Docs == "" {
			t.Errorf("guidance %q has no next step or docs path", id)
		}
	}
}

func TestAnUnlistedCodeGetsTheFallback(t *testing.T) {
	document, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := document.Lookup("ws", "minted_after_this_build", ""); got != document.Errors.Fallback {
		t.Fatalf("got %q, want the fallback %q", got, document.Errors.Fallback)
	}
}

func TestLookupTriesTheReasonThenTheCode(t *testing.T) {
	document, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, reason, want string
	}{
		{"mapped reason", "redirect_not_allowed", "sign-in.redirect-not-registered"},
		{"no reason", "", "sign-in.handoff-request-invalid"},
		{"unmapped reason", "minted_after_this_build", "sign-in.handoff-request-invalid"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := document.Lookup("rest", "invalid_handoff_request", c.reason); got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestTamperedDocumentIsRefused(t *testing.T) {
	if _, err := verify([]byte("{}"), EmbeddedDigest); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("error %v, want integrity", err)
	}
}
