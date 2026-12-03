package main

import (
	"context"
	"encoding/csv"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"metabase-templates/internal/jsonx"
)

// maxJSONRows is Metabase's row limit on a dashboard card query. A result this long may have been cut off.
const maxJSONRows = 2000

type paramFlags []string

func (p *paramFlags) String() string     { return strings.Join(*p, ",") }
func (p *paramFlags) Set(v string) error { *p = append(*p, v); return nil }

// cmdResults runs the cards of one dashboard with chosen filter values and writes each result to a CSV file.
// It only reads: it posts card queries, the same way the dashboard page does, and changes nothing in Metabase.
func cmdResults(args []string) error {
	fs := flag.NewFlagSet("results", flag.ContinueOnError)
	var opt common
	opt.flags(fs)
	dashboard := fs.String("dashboard", "", "dashboard id, or part of its name (needs --collection)")
	cardFilter := fs.String("card", "", "only cards whose name contains this text")
	out := fs.String("out", "", "folder for the CSV files (default ~/Downloads/mb-results)")
	timeout := fs.Duration("timeout", 120*time.Second, "per-card query timeout")
	var params paramFlags
	fs.Var(&params, "param", `filter value as slug=value, repeatable, for example --param region=North --param fy=2026`)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *dashboard == "" {
		return fmt.Errorf("--dashboard is required")
	}
	given := map[string]string{}
	for _, p := range params {
		slug, value, ok := strings.Cut(p, "=")
		if !ok || slug == "" {
			return fmt.Errorf("--param %q: use slug=value", p)
		}
		given[slug] = value
	}
	cfg, client, err := connect(opt)
	if err != nil {
		return err
	}
	ctx := context.Background()
	id, err := findDashboard(ctx, client, cfg.Collection, *dashboard)
	if err != nil {
		return err
	}
	body, err := client.Get(ctx, fmt.Sprintf("/dashboard/%d", id))
	if err != nil {
		return err
	}
	dash, _ := jsonx.Map(body)
	dashName, _ := jsonx.String(dash["name"])
	slugs, err := dashboardParams(dash, given)
	if err != nil {
		return err
	}
	dir := *out
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, "Downloads", "mb-results")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	fmt.Printf("dashboard %d: %s\n", id, dashName)
	cards, _ := jsonx.Slice(dash["dashcards"])
	written := 0
	for _, item := range cards {
		dc, _ := jsonx.Map(item)
		card, _ := jsonx.Map(dc["card"])
		cardID, ok := jsonx.Int(card["id"])
		dcID, _ := jsonx.Int(dc["id"])
		name, _ := jsonx.String(card["name"])
		if !ok || cardID == 0 || !strings.Contains(strings.ToLower(name), strings.ToLower(*cardFilter)) {
			continue
		}
		path := fmt.Sprintf("/dashboard/%d/dashcard/%d/card/%d/query", id, dcID, cardID)
		queryCtx, cancel := context.WithTimeout(ctx, *timeout)
		result, err := client.Post(queryCtx, path, map[string]any{"parameters": cardParams(dc, slugs)})
		cancel()
		if err != nil {
			fmt.Printf("  failed  %s: %v\n", name, err)
			continue
		}
		file := filepath.Join(dir, fileName(dashName, name)+".csv")
		rows, err := writeCSV(file, result)
		if err != nil {
			fmt.Printf("  failed  %s: %v\n", name, err)
			continue
		}
		note := ""
		if rows >= maxJSONRows {
			note = fmt.Sprintf("  (%d rows is Metabase's limit, so the result may be cut off)", maxJSONRows)
		}
		fmt.Printf("  %5d rows  %s%s\n", rows, file, note)
		written++
	}
	if written == 0 {
		return fmt.Errorf("no cards written: check --card and the dashboard")
	}
	return nil
}

func findDashboard(ctx context.Context, client interface {
	List(context.Context, string) ([]any, error)
	FindCollection(context.Context, string) (int, map[string]any, error)
}, collection, want string) (int, error) {
	if id, err := strconv.Atoi(want); err == nil {
		return id, nil
	}
	collectionID, _, err := client.FindCollection(ctx, collection)
	if err != nil || collectionID == 0 {
		return 0, fmt.Errorf("collection %q not found (a dashboard name needs --collection)", collection)
	}
	items, err := client.List(ctx, fmt.Sprintf("/collection/%d/items", collectionID))
	if err != nil {
		return 0, err
	}
	var found []int
	for _, item := range items {
		m, _ := jsonx.Map(item)
		name, _ := jsonx.String(m["name"])
		if model, _ := jsonx.String(m["model"]); model == "dashboard" && strings.Contains(strings.ToLower(name), strings.ToLower(want)) {
			id, _ := jsonx.Int(m["id"])
			found = append(found, id)
		}
	}
	if len(found) != 1 {
		return 0, fmt.Errorf("%d dashboards match %q: use the dashboard id", len(found), want)
	}
	return found[0], nil
}

// dashParam is one dashboard filter with the value to send.
type dashParam struct {
	id, typ string
	value   any
}

// dashboardParams picks a value for each filter: the one given, else the dashboard's own default, as the page does.
func dashboardParams(dash map[string]any, given map[string]string) (map[string]dashParam, error) {
	out := map[string]dashParam{}
	params, _ := jsonx.Slice(dash["parameters"])
	known := map[string]bool{}
	for _, item := range params {
		p, _ := jsonx.Map(item)
		slug, _ := jsonx.String(p["slug"])
		id, _ := jsonx.String(p["id"])
		typ, _ := jsonx.String(p["type"])
		known[slug] = true
		if v, ok := given[slug]; ok {
			out[id] = dashParam{id, typ, []any{v}}
		} else if p["default"] != nil {
			out[id] = dashParam{id, typ, p["default"]}
		}
	}
	for slug := range given {
		if !known[slug] {
			return nil, fmt.Errorf("the dashboard has no filter %q", slug)
		}
	}
	return out, nil
}

// cardParams turns the chosen values into the parameter list one card takes, using the card's own filter mappings.
func cardParams(dc map[string]any, values map[string]dashParam) []map[string]any {
	var list []map[string]any
	mappings, _ := jsonx.Slice(dc["parameter_mappings"])
	for _, item := range mappings {
		m, _ := jsonx.Map(item)
		id, _ := jsonx.String(m["parameter_id"])
		if p, ok := values[id]; ok {
			value := p.value
			if _, isList := value.([]any); !isList {
				value = []any{value}
			}
			list = append(list, map[string]any{"id": p.id, "type": p.typ, "target": m["target"], "value": value})
		}
	}
	return list
}

func writeCSV(path string, result any) (int, error) {
	res, _ := jsonx.Map(result)
	if status, _ := jsonx.String(res["status"]); status == "failed" {
		msg, _ := jsonx.String(res["error"])
		return 0, fmt.Errorf("query failed: %s", msg)
	}
	data, _ := jsonx.Map(res["data"])
	cols, _ := jsonx.Slice(data["cols"])
	rows, _ := jsonx.Slice(data["rows"])
	file, err := os.Create(path)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	w := csv.NewWriter(file)
	var header []string
	for _, c := range cols {
		col, _ := jsonx.Map(c)
		name, _ := jsonx.String(col["display_name"])
		header = append(header, name)
	}
	if err := w.Write(header); err != nil {
		return 0, err
	}
	for _, r := range rows {
		cells, _ := jsonx.Slice(r)
		line := make([]string, len(cells))
		for i, cell := range cells {
			line[i] = cellText(cell)
		}
		if err := w.Write(line); err != nil {
			return 0, err
		}
	}
	w.Flush()
	return len(rows), w.Error()
}

func cellText(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return fmt.Sprint(t)
	}
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9]+`)

func fileName(dashboard, card string) string {
	name := strings.Trim(unsafeName.ReplaceAllString(dashboard+" - "+card, "_"), "_")
	if len(name) > 120 {
		name = name[:120]
	}
	return name
}
