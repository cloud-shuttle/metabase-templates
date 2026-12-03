package metabase

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSupportedTemplateVersion(t *testing.T) {
	if err := SupportedTemplateVersion(""); err != nil {
		t.Fatal(err)
	}
	if err := SupportedTemplateVersion("v0.50.0"); err != nil {
		t.Fatal(err)
	}
	if err := SupportedTemplateVersion("not-a-release"); err == nil {
		t.Fatal("expected an unrecognized version to be refused")
	}
}

func TestParseVersion(t *testing.T) {
	v, ok := ParseVersion("v0.46.6")
	if !ok || !v.Before(0, 47) || v.Before(0, 46) {
		t.Fatalf("%+v %v", v, ok)
	}
	current, ok := ParseVersion("v1.52.1")
	if !ok || current.Before(0, 48) {
		t.Fatalf("1.x should be current: %+v", current)
	}
	snap, ok := ParseVersion("v0.49.3-SNAPSHOT")
	if !ok || snap.Minor != 49 {
		t.Fatalf("%+v", snap)
	}
}

func TestLoginUsesSessionHeader(t *testing.T) {
	var sawKey, sawSession bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/session":
			w.Write([]byte(`{"id":"sess-1"}`))
		case "/api/user/current":
			if r.Header.Get("x-api-key") != "" {
				sawKey = true
			}
			if r.Header.Get("X-Metabase-Session") == "sess-1" {
				sawSession = true
			}
			w.Write([]byte(`{"email":"a@b.c"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	client, err := Connect(context.Background(), Credentials{
		URL: srv.URL, Username: "a@b.c", Password: "secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Get(context.Background(), "/user/current"); err != nil {
		t.Fatal(err)
	}
	if sawKey || !sawSession {
		t.Fatalf("key=%v session=%v", sawKey, sawSession)
	}
}

func TestLayoutFallsBackToCardPosts(t *testing.T) {
	var posts int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch {
		case r.URL.Path == "/api/session/properties":
			w.Write([]byte(`{"version":{"tag":"v0.46.6"}}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/cards"):
			posts++
			if !strings.Contains(string(body), `"cardId":9`) {
				t.Errorf("legacy post body: %s", body)
			}
			w.Write([]byte(`{"id":1}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	client := New(srv.URL, "test-key")
	_, err := client.ReplaceDashcards(context.Background(), 3, []map[string]any{
		{"card_id": 9, "row": 0, "col": 0, "size_x": 4, "size_y": 3},
	}, []map[string]any{{"id": -1, "name": "Monthly"}})
	if err != nil {
		t.Fatal(err)
	}
	if posts != 1 {
		t.Fatalf("posts = %d", posts)
	}
}

func TestListPages(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("offset") == "0" {
			w.Write([]byte(`{"total":2,"data":[{"id":1}]}`))
			return
		}
		w.Write([]byte(`{"total":2,"data":[{"id":2}]}`))
	}))
	defer srv.Close()
	client := New(srv.URL, "k")
	items, err := client.List(context.Background(), "/collection/1/items")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("items = %d", len(items))
	}
}
