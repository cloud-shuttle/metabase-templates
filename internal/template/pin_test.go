package template

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"metabase-templates/internal/jsonx"
	"metabase-templates/internal/metabase"
	"metabase-templates/internal/profile"
)

func TestModularizeKeepsAPinAndOmitsAnUnpinnedDashboard(t *testing.T) {
	pinned, _ := modularize(map[string]any{
		"name":                "Orders",
		"description":         "",
		"collection_position": 2,
		"parameters":          []any{},
		"dashcards":           []any{},
	}, 1, nil)
	pos, ok := jsonx.Int(pinned["collection_position"])
	if !ok || pos != 2 {
		t.Fatalf("collection_position = %#v", pinned["collection_position"])
	}

	unpinned, _ := modularize(map[string]any{
		"name":                "Orders",
		"description":         "",
		"collection_position": nil,
		"parameters":          []any{},
		"dashcards":           []any{},
	}, 1, nil)
	if _, ok := unpinned["collection_position"]; ok {
		t.Fatalf("unpinned dashboard recorded %#v", unpinned["collection_position"])
	}
}

func TestDeploySendsCollectionPosition(t *testing.T) {
	meta := &metabase.Metadata{Tables: map[string]metabase.Table{
		"orders": {ID: 3, Fields: map[string]int{}},
	}}
	ctx := context.Background()

	t.Run("template position", func(t *testing.T) {
		bodies := deployOrders(t, ctx, meta, 4, Options{})
		if got := pinRequests(bodies); len(got) != 1 || got[0] != 4 {
			t.Fatalf("pin requests = %v", got)
		}
	})
	t.Run("pin flag", func(t *testing.T) {
		bodies := deployOrders(t, ctx, meta, 0, Options{Pin: true})
		if got := pinRequests(bodies); len(got) != 1 || got[0] != 1 {
			t.Fatalf("pin requests = %v", got)
		}
	})
	t.Run("unpinned", func(t *testing.T) {
		bodies := deployOrders(t, ctx, meta, 0, Options{})
		if got := pinRequests(bodies); len(got) != 0 {
			t.Fatalf("pin requests = %v", got)
		}
	})
}

func deployOrders(t *testing.T, ctx context.Context, meta *metabase.Metadata, position int, opts Options) []map[string]any {
	t.Helper()
	var mu sync.Mutex
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if r.Method == http.MethodPut && r.URL.Path == "/api/dashboard/10" && len(raw) > 0 {
			parsed, err := jsonx.Unmarshal(raw)
			if err != nil {
				t.Errorf("decode put: %v", err)
			} else if body, ok := jsonx.Map(parsed); ok {
				mu.Lock()
				bodies = append(bodies, body)
				mu.Unlock()
			}
		}
		switch {
		case r.URL.Path == "/api/session/properties":
			w.Write([]byte(`{"version":{"tag":"v0.47.0"}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/dashboard":
			w.Write([]byte(`{"id":10}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/card":
			w.Write([]byte(`{"id":100}`))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	if err := Init(dir, "orders", "Analytics"); err != nil {
		t.Fatal(err)
	}
	bundle, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if position > 0 {
		bundle.Dashboard["collection_position"] = position
	}
	draft, err := Prepare(bundle, profile.Identity())
	if err != nil {
		t.Fatal(err)
	}
	client := metabase.New(srv.URL, "k")
	if _, err := Deploy(ctx, client, draft, 36, meta, profile.Identity(), 1, 2, opts); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	return bodies
}

func pinRequests(bodies []map[string]any) []int {
	var got []int
	for _, body := range bodies {
		if pos, ok := jsonx.Int(body["collection_position"]); ok {
			got = append(got, pos)
		}
	}
	return got
}
