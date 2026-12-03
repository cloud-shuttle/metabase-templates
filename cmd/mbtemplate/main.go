package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"metabase-templates/internal/access"
	"metabase-templates/internal/check"
	"metabase-templates/internal/config"
	"metabase-templates/internal/jsonx"
	"metabase-templates/internal/mapping"
	"metabase-templates/internal/metabase"
	"metabase-templates/internal/profile"
	"metabase-templates/internal/profile/marts"
	"metabase-templates/internal/resolve"
	"metabase-templates/internal/template"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "export":
		err = cmdExport(os.Args[2:])
	case "apply":
		err = cmdApply(os.Args[2:])
	case "prune":
		err = cmdPrune(os.Args[2:])
	case "results":
		err = cmdResults(os.Args[2:])
	case "bake":
		err = cmdBake(os.Args[2:])
	case "check":
		err = cmdCheck(os.Args[2:])
	case "diff":
		err = cmdDiff(os.Args[2:])
	case "init":
		err = cmdInit(os.Args[2:])
	case "access":
		err = cmdAccess(os.Args[2:])
	case "people":
		err = cmdPeople(os.Args[2:])
	case "databases":
		err = cmdDatabases(os.Args[2:])
	case "embedding":
		err = cmdEmbedding(os.Args[2:])
	case "subscriptions":
		err = cmdSubscriptions(os.Args[2:])
	case "-h", "--help", "help":
		usage()
		return
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `mbtemplate templates Metabase dashboards.

  export   pull dashboards into dashboard.json + cards/*.json
  apply    rewrite templates and create or update them in a target collection. --pin pins a dashboard in that collection
  diff     show what apply would change
  init     write a one-card dashboard for a table
  bake     resolve templates against a schema file, without calling Metabase
  check    run each tile in a collection and classify it
  prune    list (or with --archive, archive) dashboards in a collection that no template produces
  results  run one dashboard's cards with chosen filters and write each result to a CSV file (read only)
  access         export or apply group, collection, and database grants
  people         export or apply users by email, without passwords
  databases      export or apply database connections; passwords stay in the environment
  embedding      set the embedding secret from METABASE_EMBEDDING_SECRET
  subscriptions  export or apply email subscriptions for dashboards

Profiles:
  identity   keep column names and only substitute ids (default)
  marts      rename tables and columns using the built-in example map
  <file.json> custom rename tables

Point --url at the instance. http://localhost:3000 is a self-hosted Metabase.

Authentication, in order: METABASE_API_KEY, METABASE_SESSION, or
METABASE_USERNAME and METABASE_PASSWORD. API keys and session login both work
on current open-source Metabase. A password login is POST /api/session.

Pass --database and --collection, or define a named target in mbstemplate.json.
A named target wins over those flags. The new dashboard is wired before the
previous one of the same name is archived.
`)
}

type common struct {
	config     string
	target     string
	url        string
	database   string
	schema     string
	collection string
	profile    string
}

func (c *common) flags(fs *flag.FlagSet) {
	fs.StringVar(&c.config, "config", "", "path to mbstemplate.json (default ./mbtemplate.json if present)")
	fs.StringVar(&c.target, "target", "", "staging, production, or a target name from the config file")
	fs.StringVar(&c.url, "url", "", "Metabase URL")
	fs.StringVar(&c.database, "database", "", "Metabase database name")
	fs.StringVar(&c.schema, "schema", "", "ClickHouse schema prefix written into native SQL")
	fs.StringVar(&c.collection, "collection", "", "destination collection name")
	fs.StringVar(&c.profile, "profile", "identity", "identity, marts, or a mapping JSON file")
}

func (c *common) resolved() (config.Resolved, error) {
	file, err := config.LoadFile(c.config)
	if err != nil {
		return config.Resolved{}, err
	}
	return config.Resolve(file, c.target, c.url, c.database, c.schema, c.collection)
}

func connect(opt common) (config.Resolved, *metabase.Client, error) {
	cfg, err := opt.resolved()
	if err != nil {
		return cfg, nil, err
	}
	if err := cfg.RequireEndpoint(); err != nil {
		return cfg, nil, err
	}
	client, err := metabase.Connect(context.Background(), metabase.Credentials{
		URL:      cfg.URL,
		APIKey:   cfg.APIKey,
		Session:  cfg.Session,
		Username: cfg.Username,
		Password: cfg.Password,
	})
	return cfg, client, err
}

func loadProfile(name, schema string) (*profile.Profile, error) {
	switch name {
	case "marts":
		return marts.New(schema), nil
	case "", "identity":
		return profile.Identity(), nil
	default:
		raw, err := os.ReadFile(name)
		if err != nil {
			return nil, err
		}
		set, err := mapping.Parse(raw)
		if err != nil {
			return nil, fmt.Errorf("profile %s: %w", name, err)
		}
		return &profile.Profile{Name: name, Maps: set}, nil
	}
}

func cmdExport(args []string) error {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	var opt common
	opt.flags(fs)
	dashboards := fs.String("dashboards", "", "comma-separated dashboard ids")
	out := fs.String("out", "templates/new", "directory for dashboard folders")
	deps := fs.String("deps", "templates/deps", "directory for source-card templates")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, client, err := connect(opt)
	if err != nil {
		return err
	}
	if err := cfg.RequireDatabaseName(); err != nil {
		return err
	}
	ids, err := parseIDs(*dashboards)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return fmt.Errorf("pass --dashboards")
	}
	ctx := context.Background()
	dbID, err := client.FindDatabase(ctx, cfg.Database)
	if err != nil {
		return err
	}
	meta, err := client.FetchMetadata(ctx, dbID)
	if err != nil {
		return err
	}
	for _, id := range ids {
		dir, err := template.Export(ctx, client, id, dbID, template.FieldIndex(meta), *out, *deps)
		if err != nil {
			return err
		}
		fmt.Printf("exported %d -> %s\n", id, dir)
	}
	return nil
}

func cmdApply(args []string) error {
	fs := flag.NewFlagSet("apply", flag.ContinueOnError)
	var opt common
	opt.flags(fs)
	templates := fs.String("templates", "templates/new", "directory of dashboard folders")
	only := fs.String("only", "", "apply one folder name")
	deps := fs.String("deps", "", "dependency card directory (default: sibling deps/)")
	suffix := fs.String("suffix", " (V2)", "appended to the dashboard name")
	replace := fs.Bool("replace", false, "archive an older dashboard of the same name after the new grid is saved")
	pin := fs.Bool("pin", false, "pin dashboards that have no collection_position, placing them first. A position saved in the template is always applied")
	force := fs.Bool("force", false, "overwrite cards and filters that were edited in Metabase")
	checkTimeout := fs.Duration("check-timeout", 120*time.Second, "per-tile query timeout after apply")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, client, err := connect(opt)
	if err != nil {
		return err
	}
	if err := cfg.RequireDatabaseName(); err != nil {
		return err
	}
	prof, err := loadProfile(opt.profile, cfg.Schema)
	if err != nil {
		return err
	}
	fmt.Printf("target %s\n  database:   %s\n  schema:     %s\n  collection: %s\n  profile:    %s\n",
		or(cfg.Name, "custom"), cfg.Database, cfg.Schema, or(cfg.Collection, "from template"), prof.Name)
	ctx := context.Background()
	dbID, err := client.FindDatabase(ctx, cfg.Database)
	if err != nil {
		return err
	}
	meta, err := client.FetchMetadata(ctx, dbID)
	if err != nil {
		return err
	}
	knownDashboards := map[string]int{}
	if items, err := client.List(ctx, "/dashboard"); err == nil {
		for _, item := range items {
			if m, ok := jsonx.Map(item); ok {
				if id, ok := jsonx.Int(m["id"]); ok {
					name, _ := jsonx.String(m["name"])
					knownDashboards[name] = id
				}
			}
		}
	}
	dirs, err := selectDirs(*templates, *only)
	if err != nil {
		return err
	}
	depsDir := *deps
	if depsDir == "" {
		depsDir = filepath.Join(filepath.Dir(*templates), "deps")
	}
	var failed int
	for _, dir := range dirs {
		bundle, err := template.Load(dir)
		if err != nil {
			return err
		}
		if err := template.AttachDeps(bundle, depsDir); err != nil {
			return err
		}
		if tag, ok := bundle.Dashboard["metabase_version"].(string); ok {
			if err := metabase.SupportedTemplateVersion(tag); err != nil {
				return err
			}
		}
		draft, err := template.Prepare(bundle, prof)
		if err != nil {
			return err
		}
		collectionName := template.CollectionName(cfg.Collection, bundle.Dashboard)
		if collectionName == "" {
			return fmt.Errorf("%s: pass --collection or set collection in dashboard.json", dir)
		}
		collectionID, err := template.EnsureCollection(ctx, client, collectionName, 0)
		if err != nil {
			return err
		}
		questionsID, err := template.EnsureCollection(ctx, client, draft.Name+" Questions", collectionID)
		if err != nil {
			return err
		}
		state, _, err := template.LoadState(dir)
		if err != nil {
			return err
		}
		if detected := client.DetectVersion(ctx); detected.Raw != "" {
			state.Version = detected.Raw
		}
		if state.DashboardID != 0 && !*force {
			drifted, err := template.Drift(ctx, client, draft, state)
			if err != nil {
				return err
			}
			if len(drifted) > 0 {
				for _, line := range drifted {
					fmt.Println(line)
				}
				return fmt.Errorf("%s was edited in Metabase; re-run with --force to overwrite", draft.Name)
			}
		}
		result, err := template.Deploy(ctx, client, draft, dbID, meta, prof, collectionID, questionsID, template.Options{
			Suffix:  *suffix,
			Replace: *replace,
			Pin:     *pin,
			State:   state,
			DashboardID: func(name string) (int, bool) {
				if id, ok := knownDashboards[name]; ok {
					return id, true
				}
				id, ok := knownDashboards[name+*suffix]
				return id, ok
			},
		})
		if err != nil {
			fmt.Printf("failed %s: %v\n", draft.Name, err)
			failed++
			continue
		}
		verb := "created"
		if result.Updated {
			verb = "updated"
		}
		result.State, err = template.Stamp(draft, dbID, meta, prof, result.State)
		if err != nil {
			return err
		}
		if err := template.Commit(ctx, client, dir, result.State, draft.Name, *checkTimeout); err != nil {
			fmt.Printf("%s %s -> dashboard %d, then check failed: %v\n", verb, draft.Name, result.DashboardID, err)
			failed++
			continue
		}
		knownDashboards[draft.Name] = result.DashboardID
		knownDashboards[draft.Name+*suffix] = result.DashboardID
		fmt.Printf("%s %s -> dashboard %d (%d new cards, %d skipped)\n", verb, draft.Name, result.DashboardID, result.Created, len(result.Skipped))
		for _, warning := range result.Warnings {
			fmt.Printf("  warning: %s\n", warning)
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d dashboard(s) failed", failed)
	}
	return nil
}

func cmdBake(args []string) error {
	fs := flag.NewFlagSet("bake", flag.ContinueOnError)
	var opt common
	opt.flags(fs)
	templates := fs.String("templates", "templates/new", "directory of dashboard folders")
	only := fs.String("only", "", "bake one folder name")
	schemaPath := fs.String("schema", "", "offline schema JSON from the target database")
	dbID := fs.Int("database-id", 1, "database id written into resolved queries")
	out := fs.String("out", "", "optional directory for resolved JSON")
	deps := fs.String("deps", "", "dependency card directory (default: sibling deps/)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *schemaPath == "" {
		return fmt.Errorf("pass --schema")
	}
	cfg, err := opt.resolved()
	if err != nil {
		return err
	}
	prof, err := loadProfile(opt.profile, cfg.Schema)
	if err != nil {
		return err
	}
	meta, err := metabase.LoadSchema(*schemaPath)
	if err != nil {
		return err
	}
	dirs, err := selectDirs(*templates, *only)
	if err != nil {
		return err
	}
	depsDir := *deps
	if depsDir == "" {
		depsDir = filepath.Join(filepath.Dir(*templates), "deps")
	}
	unresolved := 0
	for _, dir := range dirs {
		bundle, err := template.Load(dir)
		if err != nil {
			return err
		}
		if err := template.AttachDeps(bundle, depsDir); err != nil {
			return err
		}
		draft, err := template.Prepare(bundle, prof)
		if err != nil {
			return err
		}
		ctx := &resolve.Ctx{
			DBID:              *dbID,
			Meta:              meta,
			Maps:              prof.Maps,
			EngagementSources: prof.Engage,
			LookupJoinAlias:   prof.LookupAlias,
			LookupTable:       prof.LookupTable,
			RewriteSQL: func(sql string) string {
				return prof.RewriteSQL(sql, meta)
			},
			CardIDs: map[int]int{},
		}
		for _, card := range draft.Cards {
			if id, ok := intFrom(card["original_id"]); ok {
				ctx.CardIDs[id] = 15000 + id
			}
		}
		resolved, err := template.Resolve(draft, ctx)
		if err != nil {
			return fmt.Errorf("%s: %w", draft.Name, err)
		}
		fmt.Printf("%s: %d cards resolved, %d skipped\n", draft.Name, len(resolved.Cards), len(resolved.Skipped))
		for _, warning := range resolved.Warnings {
			fmt.Printf("  warning: %s\n", warning)
		}
		unresolved += len(resolved.Skipped)
		if *out != "" {
			payload := map[string]any{
				"name": draft.Name, "parameters": resolved.Parameters,
				"tabs": resolved.Tabs, "cards": resolved.Cards,
			}
			raw, err := json.MarshalIndent(payload, "", "  ")
			if err != nil {
				return err
			}
			dest := filepath.Join(*out, filepath.Base(dir)+".json")
			if err := os.MkdirAll(*out, 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(dest, append(raw, '\n'), 0o644); err != nil {
				return err
			}
		}
	}
	if unresolved > 0 {
		return fmt.Errorf("%d card(s) did not resolve against %s", unresolved, *schemaPath)
	}
	return nil
}

func cmdCheck(args []string) error {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	var opt common
	opt.flags(fs)
	reportPath := fs.String("report", "", "write the JSON report to this path")
	timeout := fs.Duration("timeout", 120*time.Second, "per-tile query timeout")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, client, err := connect(opt)
	if err != nil {
		return err
	}
	if err := cfg.RequireDatabase(); err != nil {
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
	report, err := check.Collection(ctx, client, collectionID, cfg.Collection, *timeout)
	if err != nil {
		return err
	}
	counts := report.Summary()
	fmt.Printf("%s: %d tiles\n", cfg.Collection, len(report.Tiles))
	for _, status := range []check.Status{check.OK, check.NoData, check.MissingCols, check.QueryFail} {
		fmt.Printf("  %-12s %d\n", status, counts[status])
	}
	for _, tile := range report.Tiles {
		if tile.Status == check.OK {
			continue
		}
		fmt.Printf("  %s  %s / %s (%d)\n", tile.Status, tile.Dashboard, tile.CardName, tile.CardID)
	}
	if *reportPath != "" {
		raw, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(*reportPath, append(raw, '\n'), 0o644); err != nil {
			return err
		}
	}
	if counts[check.QueryFail] > 0 {
		return fmt.Errorf("%d tile(s) failed", counts[check.QueryFail])
	}
	return nil
}

func cmdDiff(args []string) error {
	fs := flag.NewFlagSet("diff", flag.ContinueOnError)
	var opt common
	opt.flags(fs)
	templates := fs.String("templates", "templates/new", "directory of dashboard folders")
	only := fs.String("only", "", "diff one folder name")
	deps := fs.String("deps", "", "dependency card directory (default: sibling deps/)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, client, err := connect(opt)
	if err != nil {
		return err
	}
	if err := cfg.RequireDatabaseName(); err != nil {
		return err
	}
	prof, err := loadProfile(opt.profile, cfg.Schema)
	if err != nil {
		return err
	}
	ctx := context.Background()
	dbID, err := client.FindDatabase(ctx, cfg.Database)
	if err != nil {
		return err
	}
	meta, err := client.FetchMetadata(ctx, dbID)
	if err != nil {
		return err
	}
	dirs, err := selectDirs(*templates, *only)
	if err != nil {
		return err
	}
	depsDir := *deps
	if depsDir == "" {
		depsDir = filepath.Join(filepath.Dir(*templates), "deps")
	}
	for _, dir := range dirs {
		bundle, err := template.Load(dir)
		if err != nil {
			return err
		}
		if err := template.AttachDeps(bundle, depsDir); err != nil {
			return err
		}
		draft, err := template.Prepare(bundle, prof)
		if err != nil {
			return err
		}
		state, _, err := template.LoadState(dir)
		if err != nil {
			return err
		}
		lines, err := template.Diff(ctx, client, draft, dbID, meta, prof, state)
		if err != nil {
			return fmt.Errorf("%s: %w", draft.Name, err)
		}
		for _, line := range lines {
			fmt.Println(line)
		}
	}
	return nil
}

func cmdInit(args []string) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	table := fs.String("table", "", "table the first card counts")
	collection := fs.String("collection", "", "collection name recorded on the template")
	out := fs.String("out", "", "dashboard directory to write")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *table == "" || *out == "" {
		return fmt.Errorf("pass --table and --out")
	}
	if err := template.Init(*out, *table, *collection); err != nil {
		return err
	}
	fmt.Printf("wrote %s\n", *out)
	return nil
}

func cmdAccess(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("use access export or access apply")
	}
	switch args[0] {
	case "export":
		return cmdAccessExport(args[1:])
	case "apply":
		return cmdAccessApply(args[1:])
	default:
		return fmt.Errorf("use access export or access apply")
	}
}

func cmdAccessExport(args []string) error {
	fs := flag.NewFlagSet("access export", flag.ContinueOnError)
	var opt common
	opt.flags(fs)
	out := fs.String("out", "access.yaml", "path to write")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, client, err := connect(opt)
	if err != nil {
		return err
	}
	file, err := access.Export(context.Background(), client)
	if err != nil {
		return err
	}
	if err := access.Save(*out, file); err != nil {
		return err
	}
	fmt.Printf("wrote %s (%d groups)\n", *out, len(file.Groups))
	return nil
}

func cmdAccessApply(args []string) error {
	fs := flag.NewFlagSet("access apply", flag.ContinueOnError)
	var opt common
	opt.flags(fs)
	path := fs.String("file", "access.yaml", "path to read")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, client, err := connect(opt)
	if err != nil {
		return err
	}
	file, err := access.Load(*path)
	if err != nil {
		return err
	}
	if err := access.Apply(context.Background(), client, file); err != nil {
		return err
	}
	fmt.Printf("applied %s (%d groups)\n", *path, len(file.Groups))
	return nil
}

func selectDirs(root, only string) ([]string, error) {
	if only != "" {
		dir := filepath.Join(root, only)
		if _, err := os.Stat(filepath.Join(dir, "dashboard.json")); err != nil {
			return nil, fmt.Errorf("template %s not found", dir)
		}
		return []string{dir}, nil
	}
	return template.Discover(root)
}

func parseIDs(raw string) ([]int, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var ids []int
	for _, part := range strings.Split(raw, ",") {
		id, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil {
			return nil, fmt.Errorf("dashboard id %q", part)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func intFrom(v any) (int, bool) {
	switch t := v.(type) {
	case int:
		return t, true
	case int64:
		return int(t), true
	case float64:
		return int(t), true
	case json.Number:
		i, err := t.Int64()
		return int(i), err == nil
	default:
		return 0, false
	}
}

func or(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}
