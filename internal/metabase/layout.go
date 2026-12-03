package metabase

import (
	"context"
	"fmt"
	"strings"
	"time"

	"metabase-templates/internal/jsonx"
)

// ReplaceDashcards writes a dashboard grid.
//
// Metabase 0.48 and newer, including current open-source builds, take dashcards
// on PUT /api/dashboard/:id. Metabase 0.47 takes PUT /api/dashboard/:id/cards.
// Older open-source builds add one card at a time with POST /api/dashboard/:id/cards.
// An unknown version tries those endpoints in that order.
func (c *Client) ReplaceDashcards(ctx context.Context, dashboardID int, cards []map[string]any, tabs []map[string]any) ([]string, error) {
	version := c.DetectVersion(ctx)
	var warnings []string
	if version.Before(0, 47) {
		if len(tabs) > 0 {
			warnings = append(warnings, fmt.Sprintf("Metabase %s has no dashboard tabs; cards were placed on one grid", version.Raw))
		}
		return warnings, c.postDashcards(ctx, dashboardID, cards)
	}
	if !version.Known || !version.Before(0, 48) {
		err := c.putDashboard(ctx, dashboardID, cards, tabs)
		if err == nil && c.layoutLanded(ctx, dashboardID, len(cards)) {
			return warnings, nil
		}
		if err != nil && version.Known && !unsupported(err) {
			return warnings, err
		}
	}
	warned, err := c.putDashcards(ctx, dashboardID, cards, tabs)
	if warned {
		warnings = append(warnings, "tabbed layout was rejected; cards were placed without tabs")
	}
	if err == nil || (version.Known && !unsupported(err)) {
		return warnings, err
	}
	if len(tabs) > 0 {
		warnings = append(warnings, "this Metabase rejected dashboard tabs; cards were placed on one grid")
	}
	return warnings, c.postDashcards(ctx, dashboardID, cards)
}

func (c *Client) putDashboard(ctx context.Context, dashboardID int, cards []map[string]any, tabs []map[string]any) error {
	body := map[string]any{"dashcards": cards}
	if len(tabs) > 0 {
		body["tabs"] = tabs
	}
	_, err := c.Put(ctx, fmt.Sprintf("/dashboard/%d", dashboardID), body, 300*time.Second)
	return err
}

func (c *Client) putDashcards(ctx context.Context, dashboardID int, cards []map[string]any, tabs []map[string]any) (bool, error) {
	body := map[string]any{"cards": cards}
	if len(tabs) > 0 {
		body["ordered_tabs"] = tabs
		body["tabs"] = tabs
	}
	_, err := c.Put(ctx, fmt.Sprintf("/dashboard/%d/cards", dashboardID), body, 300*time.Second)
	if err == nil || len(tabs) == 0 {
		return false, err
	}
	_, retry := c.Put(ctx, fmt.Sprintf("/dashboard/%d/cards", dashboardID), map[string]any{"cards": stripTabIDs(cards)}, 300*time.Second)
	if retry == nil {
		return true, nil
	}
	return false, err
}

func stripTabIDs(cards []map[string]any) []map[string]any {
	out := make([]map[string]any, len(cards))
	for i, card := range cards {
		next := make(map[string]any, len(card))
		for k, v := range card {
			if k == "dashboard_tab_id" || k == "dashboardtab_id" {
				continue
			}
			next[k] = v
		}
		out[i] = next
	}
	return out
}

func (c *Client) layoutLanded(ctx context.Context, dashboardID, want int) bool {
	if want == 0 {
		return true
	}
	body, err := c.Get(ctx, fmt.Sprintf("/dashboard/%d", dashboardID))
	if err != nil {
		return false
	}
	root, ok := jsonx.Map(body)
	if !ok {
		return false
	}
	for _, key := range []string{"dashcards", "ordered_cards"} {
		if list, ok := jsonx.Slice(root[key]); ok && len(list) > 0 {
			return true
		}
	}
	return false
}

func (c *Client) postDashcards(ctx context.Context, dashboardID int, cards []map[string]any) error {
	for _, card := range cards {
		payload := map[string]any{
			"row":                    card["row"],
			"col":                    card["col"],
			"sizeX":                  firstSet(card["size_x"], card["sizeX"]),
			"sizeY":                  firstSet(card["size_y"], card["sizeY"]),
			"parameter_mappings":     card["parameter_mappings"],
			"visualization_settings": card["visualization_settings"],
		}
		if id, ok := jsonx.Int(card["card_id"]); ok && id > 0 {
			payload["cardId"] = id
		}
		if _, err := c.Post(ctx, fmt.Sprintf("/dashboard/%d/cards", dashboardID), payload); err != nil {
			return err
		}
	}
	return nil
}

func firstSet(vals ...any) any {
	for _, v := range vals {
		if v != nil {
			return v
		}
	}
	return nil
}

func unsupported(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "http 404") ||
		strings.Contains(msg, "does not exist") ||
		strings.Contains(msg, "api endpoint") ||
		strings.Contains(msg, "unrecognized key") ||
		strings.Contains(msg, "invalid key") ||
		strings.Contains(msg, "disallowed key")
}
