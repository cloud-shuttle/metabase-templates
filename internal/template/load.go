// Package template loads, rewrites, and deploys Metabase dashboard templates.
package template

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"metabase-templates/internal/jsonx"
)

// Bundle is one dashboard directory: dashboard.json plus cards/*.json.
type Bundle struct {
	Dir       string
	Dashboard map[string]any
	Cards     []map[string]any
}

// Load reads a modular dashboard directory.
func Load(dir string) (*Bundle, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "dashboard.json"))
	if err != nil {
		return nil, err
	}
	dash, err := jsonx.Unmarshal(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", dir, err)
	}
	dashboard, ok := jsonx.Map(dash)
	if !ok {
		return nil, fmt.Errorf("%s: dashboard.json is not an object", dir)
	}
	cardsDir := filepath.Join(dir, "cards")
	entries, err := os.ReadDir(cardsDir)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".json") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	cards := make([]map[string]any, 0, len(names))
	for _, name := range names {
		body, err := os.ReadFile(filepath.Join(cardsDir, name))
		if err != nil {
			return nil, err
		}
		parsed, err := jsonx.Unmarshal(body)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		card, ok := jsonx.Map(parsed)
		if !ok {
			return nil, fmt.Errorf("%s: card is not an object", name)
		}
		cards = append(cards, card)
	}
	return &Bundle{Dir: dir, Dashboard: dashboard, Cards: cards}, nil
}

// Write stores a dashboard as dashboard.json plus one file per card.
func Write(dir string, dashboard map[string]any, cards []map[string]any) error {
	cardsDir := filepath.Join(dir, "cards")
	if err := os.MkdirAll(cardsDir, 0o755); err != nil {
		return err
	}
	for _, card := range cards {
		id, _ := jsonx.Int(card["original_id"])
		name, _ := jsonx.String(card["name"])
		raw, err := jsonx.MarshalIndent(card)
		if err != nil {
			return err
		}
		path := filepath.Join(cardsDir, cardFilename(id, name))
		if err := os.WriteFile(path, append(raw, '\n'), 0o644); err != nil {
			return err
		}
	}
	layout := jsonx.Clone(dashboard)
	if m, ok := jsonx.Map(layout); ok {
		delete(m, "cards")
		raw, err := jsonx.MarshalIndent(m)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, "dashboard.json"), append(raw, '\n'), 0o644)
	}
	return fmt.Errorf("dashboard is not an object")
}

func cardFilename(id int, name string) string {
	if name == "" {
		name = fmt.Sprintf("card_%d", id)
	}
	name = strings.NewReplacer(" ", "_", "/", "_", "?", "", "&", "and", ":", "_").Replace(name)
	return fmt.Sprintf("%d_%s.json", id, name)
}

// Discover returns dashboard directories under root (each contains dashboard.json).
func Discover(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var dirs []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		if _, err := os.Stat(filepath.Join(dir, "dashboard.json")); err == nil {
			dirs = append(dirs, dir)
		}
	}
	sort.Strings(dirs)
	return dirs, nil
}
