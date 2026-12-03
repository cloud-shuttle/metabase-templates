package template

import (
	"fmt"
	"os"
	"path/filepath"

	"metabase-templates/internal/jsonx"
)

// State records the Metabase ids created from one template directory.
// A later apply updates those objects instead of creating a second dashboard.
type State struct {
	DashboardID int         `json:"dashboard_id"`
	Parameters  string      `json:"parameters,omitempty"`
	Cards       []StateCard `json:"cards"`
	Version     string      `json:"metabase_version,omitempty"`
}

// StateCard maps a template original_id to the live Metabase card id.
// Signature is what apply last wrote. A different live card means someone edited it in Metabase.
type StateCard struct {
	OriginalID int    `json:"original_id"`
	ID         int    `json:"id"`
	Signature  string `json:"signature,omitempty"`
}

func (s State) cardMap() map[int]int {
	out := map[int]int{}
	for _, card := range s.Cards {
		if card.OriginalID != 0 && card.ID != 0 {
			out[card.OriginalID] = card.ID
		}
	}
	return out
}

// LoadState reads applied.json. The boolean is false when the file is absent.
func LoadState(dir string) (State, bool, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "applied.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return State{}, false, nil
		}
		return State{}, false, err
	}
	parsed, err := jsonx.Unmarshal(raw)
	if err != nil {
		return State{}, false, fmt.Errorf("applied.json: %w", err)
	}
	root, ok := jsonx.Map(parsed)
	if !ok {
		return State{}, false, fmt.Errorf("applied.json: not an object")
	}
	state := State{Version: str(root["metabase_version"]), Parameters: str(root["parameters"])}
	state.DashboardID, _ = jsonx.Int(root["dashboard_id"])
	cards, _ := jsonx.Slice(root["cards"])
	for _, item := range cards {
		m, ok := jsonx.Map(item)
		if !ok {
			continue
		}
		orig, _ := jsonx.Int(m["original_id"])
		id, _ := jsonx.Int(m["id"])
		state.Cards = append(state.Cards, StateCard{OriginalID: orig, ID: id, Signature: str(m["signature"])})
	}
	return state, true, nil
}

// SaveState writes applied.json.
func SaveState(dir string, state State) error {
	raw, err := jsonx.MarshalIndent(state)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "applied.json"), append(raw, '\n'), 0o644)
}
