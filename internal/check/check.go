// Package check runs deployed dashboard tiles and classifies each one.
package check

import (
	"context"
	"fmt"
	"strings"
	"time"

	"metabase-templates/internal/jsonx"
)

// Status is the health of one tile.
type Status string

const (
	OK          Status = "ok"
	MissingCols Status = "missing_cols"
	NoData      Status = "no_data"
	QueryFail   Status = "query_fail"
)

// Tile is one question on a dashboard.
type Tile struct {
	Dashboard string   `json:"dashboard"`
	CardID    int      `json:"card_id"`
	CardName  string   `json:"card_name"`
	Status    Status   `json:"status"`
	Issues    []string `json:"issues,omitempty"`
}

// Report is a collection health check.
type Report struct {
	Collection string `json:"collection"`
	Tiles      []Tile `json:"tiles"`
}

// API is the Metabase surface the checker uses.
type API interface {
	Get(ctx context.Context, path string) (any, error)
	Post(ctx context.Context, path string, body any) (any, error)
	List(ctx context.Context, path string) ([]any, error)
}

// Collection walks dashboards in a collection, including nested collections.
func Collection(ctx context.Context, api API, collectionID int, collectionName string, timeout time.Duration) (*Report, error) {
	report := &Report{Collection: collectionName}
	if err := walk(ctx, api, collectionID, timeout, report); err != nil {
		return nil, err
	}
	return report, nil
}

func walk(ctx context.Context, api API, collectionID int, timeout time.Duration, report *Report) error {
	items, err := api.List(ctx, fmt.Sprintf("/collection/%d/items", collectionID))
	if err != nil {
		return err
	}
	for _, item := range items {
		m, ok := jsonx.Map(item)
		if !ok {
			continue
		}
		id, _ := jsonx.Int(m["id"])
		switch str(m["model"]) {
		case "collection":
			if err := walk(ctx, api, id, timeout, report); err != nil {
				return err
			}
		case "dashboard":
			if err := addDashboard(ctx, api, id, str(m["name"]), timeout, report); err != nil {
				return err
			}
		}
	}
	return nil
}

// Dashboard checks the tiles on one dashboard.
func Dashboard(ctx context.Context, api API, id int, name string, timeout time.Duration) (*Report, error) {
	report := &Report{Collection: name}
	if err := addDashboard(ctx, api, id, name, timeout, report); err != nil {
		return nil, err
	}
	return report, nil
}

func addDashboard(ctx context.Context, api API, id int, name string, timeout time.Duration, report *Report) error {
	body, err := api.Get(ctx, fmt.Sprintf("/dashboard/%d", id))
	if err != nil {
		return err
	}
	dash, ok := jsonx.Map(body)
	if !ok {
		return nil
	}
	seen := map[int]struct{}{}
	cards, _ := jsonx.Slice(dash["dashcards"])
	for _, item := range cards {
		dc, ok := jsonx.Map(item)
		if !ok {
			continue
		}
		card, _ := jsonx.Map(dc["card"])
		cardID, ok := jsonx.Int(card["id"])
		if !ok {
			cardID, ok = jsonx.Int(dc["card_id"])
		}
		if !ok || cardID == 0 {
			continue
		}
		if _, ok := seen[cardID]; ok {
			continue
		}
		seen[cardID] = struct{}{}
		cardName := str(card["name"])
		if cardName == "" {
			cardName = fmt.Sprintf("card %d", cardID)
		}
		report.Tiles = append(report.Tiles, queryTile(ctx, api, name, cardID, cardName, timeout))
	}
	return nil
}

func queryTile(ctx context.Context, api API, dashboard string, cardID int, name string, timeout time.Duration) Tile {
	tile := Tile{Dashboard: dashboard, CardID: cardID, CardName: name, Status: OK}
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	body, err := api.Post(ctx, fmt.Sprintf("/card/%d/query", cardID), map[string]any{})
	if err != nil {
		tile.Status = QueryFail
		tile.Issues = []string{err.Error()}
		return tile
	}
	result, ok := jsonx.Map(body)
	if !ok {
		tile.Status = QueryFail
		tile.Issues = []string{"query response was not an object"}
		return tile
	}
	if str(result["status"]) == "failed" {
		tile.Status = QueryFail
		msg := str(result["error"])
		if msg == "" {
			msg = "query failed"
		}
		tile.Issues = []string{msg}
		return tile
	}
	rows, ok := jsonx.Int(result["row_count"])
	if ok && rows == 0 {
		tile.Status = NoData
		tile.Issues = []string{"query ok but zero rows"}
	}
	return tile
}

// Summary counts tiles by status.
func (r *Report) Summary() map[Status]int {
	out := map[Status]int{}
	for _, tile := range r.Tiles {
		out[tile.Status]++
	}
	return out
}

func str(v any) string {
	s, _ := jsonx.String(v)
	return strings.TrimSpace(s)
}
