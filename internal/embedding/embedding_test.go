package embedding

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"metabase-templates/internal/metabase"
)

func TestApplySendsTheSecretAndRejectsAShortValue(t *testing.T) {
	const secret = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	var saw bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(r.URL.Path, "embedding-secret-key") && strings.Contains(string(body), secret) {
			saw = true
		}
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	if err := Apply(context.Background(), metabase.New(srv.URL, "k"), secret); err != nil {
		t.Fatal(err)
	}
	if !saw {
		t.Fatal("secret was not stored")
	}
	if err := Apply(context.Background(), metabase.New(srv.URL, "k"), "short"); err == nil {
		t.Fatal("expected a length error")
	}
}
