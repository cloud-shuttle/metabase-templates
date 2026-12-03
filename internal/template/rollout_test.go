package template

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"metabase-templates/internal/jsonx"
	"metabase-templates/internal/metabase"
	"metabase-templates/internal/profile"
	"metabase-templates/internal/resolve"
)

func TestExportKeepsFiltersSeriesAndModel(t *testing.T) {
	srv := httptest.NewServer(scriptedMetabase())
	defer srv.Close()
	client := metabase.New(srv.URL, "k")
	ctx := context.Background()
	dir := t.TempDir()
	source := &metabase.Metadata{Tables: map[string]metabase.Table{
		"orders": {ID: 10, Fields: map[string]int{"total": 101}},
	}}
	out, err := Export(ctx, client, 7, 2, FieldIndex(source), dir, "")
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := Load(out)
	if err != nil {
		t.Fatal(err)
	}
	if str(bundle.Dashboard["metabase_version"]) != "v0.47.0" {
		t.Fatalf("version = %#v", bundle.Dashboard["metabase_version"])
	}
	if len(bundle.Cards) != 1 || str(bundle.Cards[0]["type"]) != "model" {
		t.Fatalf("card = %#v", bundle.Cards[0])
	}
	raw, _ := jsonx.Marshal(bundle.Dashboard["dashcards"])
	text := string(raw)
	if !strings.Contains(text, "inline_parameters") || !strings.Contains(text, "click_behavior") || !strings.Contains(text, "card_ref") {
		t.Fatalf("dashcard lost detail: %s", text)
	}
	if !strings.Contains(string(must(jsonx.Marshal(bundle.Cards[0]["dataset_query"]))), "{{field:orders.total}}") {
		t.Fatalf("query was not templated: %#v", bundle.Cards[0]["dataset_query"])
	}
}

func TestSecondApplyUpdates(t *testing.T) {
	state := &liveMetabase{version: "v0.47.0"}
	srv := httptest.NewServer(state.handler())
	defer srv.Close()
	client := metabase.New(srv.URL, "k")
	ctx := context.Background()
	dir := t.TempDir()
	if err := Init(dir, "orders", "Analytics"); err != nil {
		t.Fatal(err)
	}
	bundle, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	draft, err := Prepare(bundle, profile.Identity())
	if err != nil {
		t.Fatal(err)
	}
	meta := &metabase.Metadata{Tables: map[string]metabase.Table{
		"orders": {ID: 3, Fields: map[string]int{}},
	}}
	first, err := Deploy(ctx, client, draft, 36, meta, profile.Identity(), 1, 2, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if first.Updated || first.DashboardID == 0 {
		t.Fatalf("first result %+v", first)
	}
	second, err := Deploy(ctx, client, draft, 36, meta, profile.Identity(), 1, 2, Options{State: first.State})
	if err != nil {
		t.Fatal(err)
	}
	if !second.Updated || second.DashboardID != first.DashboardID {
		t.Fatalf("second result %+v", second)
	}
	if state.posts["/api/dashboard"] != 1 {
		t.Fatalf("dashboard creates = %d", state.posts["/api/dashboard"])
	}
	if state.puts["/api/card/100"] == 0 {
		t.Fatalf("card was not updated: %#v", state.puts)
	}
}

func TestCommitKeepsStateWhenATileFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/query") {
			w.Write([]byte(`{"status":"failed","error":"column missing"}`))
			return
		}
		w.Write([]byte(`{"dashcards":[{"card_id":100,"card":{"id":100,"name":"orders"}}]}`))
	}))
	defer srv.Close()
	client := metabase.New(srv.URL, "k")
	dir := t.TempDir()
	err := Commit(context.Background(), client, dir, State{DashboardID: 10, Cards: []StateCard{{OriginalID: 1, ID: 100}}}, "orders", 0)
	if err == nil {
		t.Fatal("expected a tile failure")
	}
	loaded, ok, loadErr := LoadState(dir)
	if loadErr != nil || !ok || loaded.DashboardID != 10 {
		t.Fatalf("state = %+v ok=%v err=%v", loaded, ok, loadErr)
	}
}

func TestInitResolvesAgainstSchema(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir, "orders", "Analytics"); err != nil {
		t.Fatal(err)
	}
	bundle, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	draft, err := Prepare(bundle, profile.Identity())
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := Resolve(draft, &resolve.Ctx{
		DBID:    36,
		Meta:    &metabase.Metadata{Tables: map[string]metabase.Table{"orders": {ID: 3, Fields: map[string]int{}}}},
		Maps:    profile.Identity().Maps,
		CardIDs: map[int]int{1: 15001},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resolved.Skipped) != 0 || len(resolved.Cards) != 1 {
		t.Fatalf("resolved %+v", resolved)
	}
}

func scriptedMetabase() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/session/properties":
			w.Write([]byte(`{"version":{"tag":"v0.47.0"}}`))
		case r.URL.Path == "/api/dashboard/7":
			w.Write([]byte(`{
				"name":"Orders","description":"","parameters":[{"id":"abc","slug":"total","type":"number/="}],
				"dashcards":[{
					"row":0,"col":0,"size_x":8,"size_y":4,
					"card":{"id":9,"name":"Orders"},
					"parameter_mappings":[{"parameter_id":"abc","card_id":9,"target":["dimension",["field",101,{"base-type":"type/Integer"}],{}]}],
					"visualization_settings":{"click_behavior":{"type":"crossfilter"}},
					"inline_parameters":["abc"],
					"series":[{"id":9,"name":"Orders"}]
				}]
			}`))
		case r.URL.Path == "/api/card/9":
			w.Write([]byte(`{
				"id":9,"name":"Orders","display":"table","type":"model","enable_embedding":true,
				"dataset_query":{"database":2,"type":"query","query":{"source-table":10,"aggregation":[["sum",["field",101,null]]]}},
				"visualization_settings":{}
			}`))
		default:
			http.NotFound(w, r)
		}
	})
}

type liveMetabase struct {
	mu       sync.Mutex
	posts    map[string]int
	puts     map[string]int
	version  string
	nextCard int
	nextDash int
}

func (s *liveMetabase) handler() http.Handler {
	s.posts = map[string]int{}
	s.puts = map[string]int{}
	s.nextCard = 100
	s.nextDash = 10
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		switch {
		case r.URL.Path == "/api/session/properties":
			w.Write([]byte(`{"version":{"tag":"` + s.version + `"}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/dashboard":
			s.posts[r.URL.Path]++
			w.Write([]byte(`{"id":10}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/card":
			s.posts[r.URL.Path]++
			w.Write([]byte(`{"id":100}`))
		case r.Method == http.MethodPut:
			s.puts[r.URL.Path]++
			io.Copy(io.Discard, r.Body)
			w.Write([]byte(`{}`))
		default:
			w.Write([]byte(`{}`))
		}
	})
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}
