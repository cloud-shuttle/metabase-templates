package main

import (
	"context"
	"flag"
	"fmt"
	"sort"

	"metabase-templates/internal/jsonx"
	"metabase-templates/internal/template"
)

// cmdPrune lists dashboards in the collection that no template produces, and archives them with --archive.
// Archived dashboards go to the Metabase trash and can be restored.
func cmdPrune(args []string) error {
	fs := flag.NewFlagSet("prune", flag.ContinueOnError)
	var opt common
	opt.flags(fs)
	templates := fs.String("templates", "templates/new", "directory of dashboard folders")
	suffix := fs.String("suffix", " (V2)", "appended to the dashboard name")
	archive := fs.Bool("archive", false, "archive the dashboards listed (default is a dry run)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, client, err := connect(opt)
	if err != nil {
		return err
	}
	ctx := context.Background()
	collectionID, _, err := client.FindCollection(ctx, cfg.Collection)
	if err != nil {
		return err
	}
	if collectionID == 0 {
		return fmt.Errorf("collection %q not found", cfg.Collection)
	}
	dirs, err := selectDirs(*templates, "")
	if err != nil {
		return err
	}
	wanted := map[string]bool{}
	for _, dir := range dirs {
		bundle, err := template.Load(dir)
		if err != nil {
			return err
		}
		name, _ := jsonx.String(bundle.Dashboard["name"])
		wanted[name+*suffix] = true
	}
	items, err := client.List(ctx, fmt.Sprintf("/collection/%d/items", collectionID))
	if err != nil {
		return err
	}
	type stale struct {
		id   int
		name string
	}
	var found []stale
	for _, item := range items {
		m, ok := jsonx.Map(item)
		if !ok {
			continue
		}
		if model, _ := jsonx.String(m["model"]); model != "dashboard" {
			continue
		}
		if archived, _ := m["archived"].(bool); archived {
			continue
		}
		name, _ := jsonx.String(m["name"])
		id, ok := jsonx.Int(m["id"])
		if ok && !wanted[name] {
			found = append(found, stale{id, name})
		}
	}
	sort.Slice(found, func(i, j int) bool { return found[i].id < found[j].id })
	fmt.Printf("collection %s: %d template dashboards, %d with no template\n", cfg.Collection, len(wanted), len(found))
	for _, s := range found {
		fmt.Printf("  %d  %s\n", s.id, s.name)
	}
	if len(found) == 0 {
		return nil
	}
	if !*archive {
		fmt.Println("dry run: nothing changed. Add --archive to move these to the Metabase trash.")
		return nil
	}
	for _, s := range found {
		if _, err := client.Put(ctx, fmt.Sprintf("/dashboard/%d", s.id), map[string]any{"archived": true}, 0); err != nil {
			return fmt.Errorf("archive dashboard %d: %w", s.id, err)
		}
		fmt.Printf("archived %d\n", s.id)
	}
	return nil
}
