package people

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"os"

	"metabase-templates/internal/metabase"
)

func TestApplyInvitesWithoutAPassword(t *testing.T) {
	var posted string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch {
		case strings.Contains(r.URL.Path, "/permissions/group"):
			w.Write([]byte(`[{"id":1,"name":"All Users"},{"id":3,"name":"Analysts"}]`))
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/user"):
			w.Write([]byte(`[]`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/user":
			posted = string(body)
			w.Write([]byte(`{"id":9}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	invited, err := Apply(context.Background(), metabase.New(srv.URL, "k"), File{Users: []User{{
		Email: "ada@example.com", FirstName: "Ada", LastName: "Lovelace", Groups: []string{"Analysts"},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(invited) != 1 {
		t.Fatalf("invited %#v", invited)
	}
	if strings.Contains(posted, "password") {
		t.Fatalf("password was sent: %s", posted)
	}
	saved := t.TempDir() + "/people.yaml"
	if err := Save(saved, File{Users: []User{{Email: "ada@example.com", FirstName: "Ada"}}}); err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(saved)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(text), "password") || strings.Contains(string(text), "secret") {
		t.Fatalf("secret written: %s", text)
	}
}
