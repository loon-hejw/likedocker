package snapshot

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise the shared-credentials provider with a disposable file and a loopback endpoint.
func TestNamespaceReusesS3ClientAndDefaultCredentials(t *testing.T) {
	temp := t.TempDir()
	credentials := filepath.Join(temp, "credentials")
	if err := os.WriteFile(credentials, []byte("[fixture]\naws_access_key_id = LOCALFIXTURE\naws_secret_access_key = fixture-only\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN", "AWS_WEB_IDENTITY_TOKEN_FILE", "AWS_ROLE_ARN"} {
		t.Setenv(key, "")
	}
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", credentials)
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(temp, "config"))
	t.Setenv("AWS_PROFILE", "fixture")
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Authorization"), "Credential=LOCALFIXTURE/") || r.URL.Path != "/tasks/session/HEAD" {
			t.Errorf("unexpected request for %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	b, err := (Profile{Endpoint: server.URL, Region: "us-east-1", Bucket: "tasks"}).Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	scoped, err := b.Under("session")
	if err != nil {
		t.Fatal(err)
	}
	if scoped.(s3Store).client != b.(s3Store).client {
		t.Fatal("namespace replaced S3 client")
	}
	h, err := scoped.Head(t.Context())
	if err != nil || h.Revision != "" {
		t.Fatalf("empty HEAD: %+v %v", h, err)
	}
}
