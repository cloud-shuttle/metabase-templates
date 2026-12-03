package template

import (
	"testing"

	"metabase-templates/internal/jsonx"
)

func TestDashboardClickLinkRoundTrip(t *testing.T) {
	viz := map[string]any{
		"click_behavior": map[string]any{"type": "link", "linkType": "dashboard", "targetId": 12},
	}
	rewritten, _ := RewriteDashboardLinks(viz, func(id int) string {
		if id == 12 {
			return "Revenue"
		}
		return ""
	}).(map[string]any)
	cb, _ := rewritten["click_behavior"].(map[string]any)
	if cb["targetId"] != "{{dashboard:Revenue}}" {
		t.Fatalf("target = %#v", cb["targetId"])
	}
	bound, _ := BindDashboardLinks(rewritten, func(name string) (int, bool) {
		if name == "Revenue" {
			return 40, true
		}
		return 0, false
	}).(map[string]any)
	cb, _ = bound["click_behavior"].(map[string]any)
	if id, _ := cb["targetId"].(int); id != 40 {
		t.Fatalf("bound = %#v", cb["targetId"])
	}
}

func TestQuestionClickLinkRoundTrip(t *testing.T) {
	viz := map[string]any{
		"click_behavior": map[string]any{"type": "link", "linkType": "question", "targetId": 42},
	}
	rewritten, _ := RewriteDashboardLinks(viz, nil).(map[string]any)
	cb, _ := rewritten["click_behavior"].(map[string]any)
	if cb["targetId"] != "{{card:42}}" {
		t.Fatalf("target = %#v", cb["targetId"])
	}
	bound, _ := BindQuestionLinks(rewritten, map[int]int{42: 420}).(map[string]any)
	cb, _ = bound["click_behavior"].(map[string]any)
	if id, _ := cb["targetId"].(int); id != 420 {
		t.Fatalf("bound = %#v", cb["targetId"])
	}
}

func TestQuestionLinkIsCreatedFirst(t *testing.T) {
	cards := []map[string]any{
		{"original_id": 2, "visualization_settings": map[string]any{
			"click_behavior": map[string]any{"linkType": "question", "targetId": "{{card:1}}"},
		}},
		{"original_id": 1, "dataset_query": map[string]any{}},
	}
	ordered := OrderCards(cards)
	first, _ := jsonx.Int(ordered[0]["original_id"])
	if first != 1 {
		t.Fatalf("first card = %d", first)
	}
}

func TestCollectionNamePrefersTheFlag(t *testing.T) {
	dash := map[string]any{"collection": "Analytics"}
	if got := CollectionName("", dash); got != "Analytics" {
		t.Fatalf("template collection = %q", got)
	}
	if got := CollectionName("Published", dash); got != "Published" {
		t.Fatalf("flag = %q", got)
	}
}
