package template

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"metabase-templates/internal/metabase"
	"metabase-templates/internal/profile"
)

func TestDriftStopsOnAMetabaseEdit(t *testing.T) {
	draft := &Draft{
		Name: "Orders",
		Cards: []map[string]any{
			{"original_id": 1, "name": "Orders", "display": "table", "dataset_query": map[string]any{
				"database": 1,
				"stages": []any{map[string]any{
					"source-table": 2,
					"aggregation":  []any{[]any{"count"}},
				}},
			}},
		},
	}
	meta := &metabase.Metadata{Tables: map[string]metabase.Table{"ORDERS": {ID: 2}}}
	state, err := Stamp(draft, 1, meta, profile.Identity(), State{
		DashboardID: 4,
		Cards:       []StateCard{{OriginalID: 1, ID: 40}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if state.Cards[0].Signature == "" {
		t.Fatal("missing signature")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/dashboard/"):
			w.Write([]byte(`{"parameters":[]}`))
		default:
			w.Write([]byte(`{"name":"Orders","display":"bar","dataset_query":{"database":1,"stages":[{"source-table":2,"aggregation":[["count"]]}]},"visualization_settings":{}}`))
		}
	}))
	defer srv.Close()
	lines, err := Drift(context.Background(), metabase.New(srv.URL, "k"), draft, state)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 1 || !strings.Contains(lines[0], "edited in Metabase") {
		t.Fatalf("lines = %#v", lines)
	}
}

func TestDriftIgnoresAnUnstampedCard(t *testing.T) {
	lines, err := Drift(context.Background(), nil, &Draft{Name: "Orders"}, State{
		DashboardID: 4,
		Cards:       []StateCard{{OriginalID: 1, ID: 40}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 0 {
		t.Fatalf("lines = %#v", lines)
	}
}
