package access

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"metabase-templates/internal/metabase"
)

func TestAccessRoundTrip(t *testing.T) {
	store := &grantStore{}
	srv := httptest.NewServer(store.handler())
	defer srv.Close()
	client := metabase.New(srv.URL, "k")
	ctx := context.Background()
	file := File{Groups: []Group{{
		Name:        "Analysts",
		Collections: []Grant{{Name: "Analytics", Access: "write"}},
		Databases:   []Grant{{Name: "Warehouse", Access: "all"}},
	}}}
	if err := Apply(ctx, client, file); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(store.collectionGraph, `"write"`) || !strings.Contains(store.collectionGraph, `"5"`) {
		t.Fatalf("collection graph: %s", store.collectionGraph)
	}
	if !strings.Contains(store.dataGraph, `"schemas":"all"`) && !strings.Contains(store.dataGraph, `"schemas": "all"`) {
		t.Fatalf("data graph: %s", store.dataGraph)
	}
	exported, err := Export(ctx, client)
	if err != nil {
		t.Fatal(err)
	}
	if len(exported.Groups) != 1 || exported.Groups[0].Name != "Analysts" {
		t.Fatalf("exported %#v", exported)
	}
	if len(exported.Groups[0].Collections) != 1 || exported.Groups[0].Collections[0].Access != "write" {
		t.Fatalf("collections %#v", exported.Groups[0].Collections)
	}
	if len(exported.Groups[0].Databases) != 1 || exported.Groups[0].Databases[0].Name != "Warehouse" {
		t.Fatalf("databases %#v", exported.Groups[0].Databases)
	}
}

func TestLimitedSchemaGrant(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/permissions/group":
			w.Write([]byte(`[{"id":3,"name":"Analysts"}]`))
		case r.URL.Path == "/api/collection":
			w.Write([]byte(`[]`))
		case r.URL.Path == "/api/collection/graph":
			w.Write([]byte(`{"revision":1,"groups":{}}`))
		case r.URL.Path == "/api/database":
			w.Write([]byte(`[{"id":8,"name":"Warehouse"}]`))
		case r.URL.Path == "/api/database/8/metadata":
			w.Write([]byte(`{"tables":[{"id":4,"name":"orders","schema":"public"}]}`))
		case r.URL.Path == "/api/permissions/graph":
			w.Write([]byte(`{"revision":1,"groups":{"3":{"8":{"schemas":{"public":{"4":"all"}}}}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	exported, err := Export(context.Background(), metabase.New(srv.URL, "k"))
	if err != nil {
		t.Fatal(err)
	}
	if len(exported.Groups) != 1 || len(exported.Groups[0].Databases) != 1 {
		t.Fatalf("%#v", exported.Groups)
	}
	db := exported.Groups[0].Databases[0]
	if db.Access != "limited" || len(db.Schemas) != 1 || db.Schemas[0].Name != "public" {
		t.Fatalf("database grant %#v", db)
	}
	if len(db.Schemas[0].Tables) != 1 || db.Schemas[0].Tables[0].Name != "orders" {
		t.Fatalf("tables %#v", db.Schemas[0].Tables)
	}
}

type grantStore struct {
	mu              sync.Mutex
	groups          string
	collectionGraph string
	dataGraph       string
}

func (s *grantStore) handler() http.Handler {
	s.groups = `[]`
	s.collectionGraph = `{"revision":1,"groups":{}}`
	s.dataGraph = `{"revision":1,"groups":{}}`
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		body, _ := io.ReadAll(r.Body)
		switch {
		case strings.Contains(r.URL.Path, "/permissions/group") && r.Method == http.MethodPost:
			s.groups = `[{"id":3,"name":"Analysts"}]`
			w.Write([]byte(`{"id":3,"name":"Analysts"}`))
		case strings.Contains(r.URL.Path, "/permissions/group"):
			w.Write([]byte(s.groups))
		case strings.Contains(r.URL.Path, "/collection/graph") && r.Method == http.MethodPut:
			s.collectionGraph = string(body)
			w.Write([]byte(s.collectionGraph))
		case strings.Contains(r.URL.Path, "/collection/graph"):
			w.Write([]byte(s.collectionGraph))
		case strings.Contains(r.URL.Path, "/permissions/graph") && r.Method == http.MethodPut:
			s.dataGraph = string(body)
			w.Write([]byte(s.dataGraph))
		case strings.Contains(r.URL.Path, "/permissions/graph"):
			w.Write([]byte(s.dataGraph))
		case strings.Contains(r.URL.Path, "/collection"):
			w.Write([]byte(`[{"id":5,"name":"Analytics"}]`))
		case strings.Contains(r.URL.Path, "/database"):
			w.Write([]byte(`[{"id":8,"name":"Warehouse"}]`))
		default:
			http.NotFound(w, r)
		}
	})
}
