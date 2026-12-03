package subscriptions

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"metabase-templates/internal/metabase"
)

func TestApplyEmailsByDashboardName(t *testing.T) {
	var posted string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch {
		case strings.Contains(r.URL.Path, "/dashboard"):
			w.Write([]byte(`[{"id":4,"name":"E-commerce Insights"}]`))
		case strings.Contains(r.URL.Path, "/user"):
			w.Write([]byte(`[{"id":8,"email":"ada@example.com"}]`))
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/notification"):
			w.Write([]byte(`[]`))
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/notification"):
			posted = string(body)
			w.Write([]byte(`{"id":3}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	err := Apply(context.Background(), metabase.New(srv.URL, "k"), File{Subscriptions: []Subscription{{
		Dashboard:  "E-commerce Insights",
		Schedule:   "0 8 * * 1",
		Recipients: []string{"ada@example.com", "external@partner.example"},
		Send:       "email",
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(posted, `"dashboard_id":4`) || !strings.Contains(posted, "external@partner.example") {
		t.Fatalf("body = %s", posted)
	}
	if strings.Contains(posted, "password") || strings.Contains(posted, "token") {
		t.Fatalf("secret in subscription: %s", posted)
	}
}
