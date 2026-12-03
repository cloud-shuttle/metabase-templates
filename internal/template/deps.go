package template

import (
	"fmt"
	"os"
	"path/filepath"

	"metabase-templates/internal/jsonx"
)

// AttachDeps loads templates/deps/{id}.json for source-card references that are
// not already a card on the dashboard.
func AttachDeps(bundle *Bundle, depsDir string) error {
	if depsDir == "" || bundle == nil {
		return nil
	}
	have := map[int]struct{}{}
	for _, card := range bundle.Cards {
		if id, ok := jsonx.Int(card["original_id"]); ok {
			have[id] = struct{}{}
		}
	}
	needed := map[int]struct{}{}
	for _, card := range bundle.Cards {
		collectSourceCards(card["dataset_query"], needed)
	}
	for id := range needed {
		if _, ok := have[id]; ok {
			continue
		}
		path := filepath.Join(depsDir, fmt.Sprintf("%d.json", id))
		body, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		parsed, err := jsonx.Unmarshal(body)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		card, ok := jsonx.Map(parsed)
		if !ok {
			return fmt.Errorf("%s: not an object", path)
		}
		if _, ok := card["original_id"]; !ok {
			card["original_id"] = id
		}
		bundle.Cards = append(bundle.Cards, card)
		have[id] = struct{}{}
	}
	return nil
}
