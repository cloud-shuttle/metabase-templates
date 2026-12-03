// Package access reads and writes group, collection, and database grants.
// The file is separate from dashboard templates.
package access

import (
	"context"
	"fmt"
	"os"
	"sort"
	"time"

	"gopkg.in/yaml.v3"

	"metabase-templates/internal/jsonx"
)

// File is an access.yaml document.
type File struct {
	Groups []Group `yaml:"groups"`
}

// Group is one permissions group and the grants it should have.
type Group struct {
	Name        string  `yaml:"name"`
	Collections []Grant `yaml:"collections,omitempty"`
	Databases   []Grant `yaml:"databases,omitempty"`
}

// Grant is access to one collection or database.
// Access is read, write, all, or none. Schemas records a grant that is narrower than the whole database.
type Grant struct {
	Name    string        `yaml:"name"`
	Access  string        `yaml:"access,omitempty"`
	Schemas []SchemaGrant `yaml:"schemas,omitempty"`
}

// SchemaGrant is one schema inside a database grant.
type SchemaGrant struct {
	Name   string       `yaml:"name"`
	Access string       `yaml:"access,omitempty"`
	Tables []TableGrant `yaml:"tables,omitempty"`
}

// TableGrant is one table inside a schema grant. Access is all or none.
type TableGrant struct {
	Name   string `yaml:"name"`
	Access string `yaml:"access"`
}

// API is the Metabase surface access import and export use.
type API interface {
	Get(ctx context.Context, path string) (any, error)
	Post(ctx context.Context, path string, body any) (any, error)
	Put(ctx context.Context, path string, body any, timeout time.Duration) (any, error)
	List(ctx context.Context, path string) ([]any, error)
}

// Load reads an access file.
func Load(path string) (File, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return File{}, err
	}
	var file File
	if err := yaml.Unmarshal(raw, &file); err != nil {
		return File{}, fmt.Errorf("%s: %w", path, err)
	}
	return file, nil
}

// Save writes an access file.
func Save(path string, file File) error {
	raw, err := yaml.Marshal(file)
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

// Export reads groups and their collection and database grants.
func Export(ctx context.Context, api API) (File, error) {
	groups, err := groupNames(ctx, api)
	if err != nil {
		return File{}, err
	}
	collections, err := collectionNames(ctx, api)
	if err != nil {
		return File{}, err
	}
	graph, err := api.Get(ctx, "/collection/graph")
	if err != nil {
		return File{}, err
	}
	root, _ := jsonx.Map(graph)
	groupGrants, _ := jsonx.Map(root["groups"])
	databases, err := databaseNames(ctx, api)
	if err != nil {
		return File{}, err
	}
	byName := map[string]*Group{}
	var order []string
	for id, name := range groups {
		grants, _ := jsonx.Map(groupGrants[fmt.Sprint(id)])
		g := &Group{Name: name}
		for key, level := range grants {
			access, _ := jsonx.String(level)
			if access == "" || access == "none" {
				continue
			}
			target := key
			if key != "root" {
				target = collections[mustInt(key)]
				if target == "" {
					continue
				}
			}
			g.Collections = append(g.Collections, Grant{Name: target, Access: access})
		}
		byName[name] = g
		order = append(order, name)
	}
	if data, err := api.Get(ctx, "/permissions/graph"); err == nil {
		tables, _ := tableNames(ctx, api, databases)
		addDatabaseGrants(data, groups, databases, tables, byName)
	}
	sort.Strings(order)
	file := File{}
	for _, name := range order {
		g := byName[name]
		if len(g.Collections) == 0 && len(g.Databases) == 0 {
			continue
		}
		file.Groups = append(file.Groups, *g)
	}
	return file, nil
}

// Apply creates missing groups and writes the grants in file.
func Apply(ctx context.Context, api API, file File) error {
	groups, err := groupNames(ctx, api)
	if err != nil {
		return err
	}
	nameToGroup := map[string]int{}
	for id, name := range groups {
		nameToGroup[name] = id
	}
	for _, group := range file.Groups {
		if _, ok := nameToGroup[group.Name]; ok {
			continue
		}
		created, err := api.Post(ctx, "/permissions/group", map[string]any{"name": group.Name})
		if err != nil {
			return fmt.Errorf("group %s: %w", group.Name, err)
		}
		body, _ := jsonx.Map(created)
		id, ok := jsonx.Int(body["id"])
		if !ok {
			return fmt.Errorf("group %s: response had no id", group.Name)
		}
		nameToGroup[group.Name] = id
	}
	collections, err := collectionIDs(ctx, api)
	if err != nil {
		return err
	}
	if err := applyCollections(ctx, api, file, nameToGroup, collections); err != nil {
		return err
	}
	return applyDatabases(ctx, api, file, nameToGroup)
}

func applyCollections(ctx context.Context, api API, file File, groups, collections map[string]int) error {
	graph, err := api.Get(ctx, "/collection/graph")
	if err != nil {
		return err
	}
	root, _ := jsonx.Map(graph)
	groupMap, _ := jsonx.Map(root["groups"])
	if groupMap == nil {
		groupMap = map[string]any{}
	}
	for _, group := range file.Groups {
		id := groups[group.Name]
		key := fmt.Sprint(id)
		grants, _ := jsonx.Map(groupMap[key])
		if grants == nil {
			grants = map[string]any{}
		}
		for _, grant := range group.Collections {
			target := grant.Name
			if grant.Name != "root" {
				collectionID, ok := collections[grant.Name]
				if !ok {
					return fmt.Errorf("collection %q not found", grant.Name)
				}
				target = fmt.Sprint(collectionID)
			}
			grants[target] = grant.Access
		}
		groupMap[key] = grants
	}
	root["groups"] = groupMap
	_, err = api.Put(ctx, "/collection/graph", root, 0)
	return err
}

func applyDatabases(ctx context.Context, api API, file File, groups map[string]int) error {
	wanted := false
	for _, group := range file.Groups {
		if len(group.Databases) > 0 {
			wanted = true
		}
	}
	if !wanted {
		return nil
	}
	graph, err := api.Get(ctx, "/permissions/graph")
	if err != nil {
		return fmt.Errorf("database permissions: %w", err)
	}
	databases, err := databaseIDs(ctx, api)
	if err != nil {
		return err
	}
	root, _ := jsonx.Map(graph)
	groupMap, _ := jsonx.Map(root["groups"])
	if groupMap == nil {
		groupMap = map[string]any{}
	}
	for _, group := range file.Groups {
		id := groups[group.Name]
		key := fmt.Sprint(id)
		grants, _ := jsonx.Map(groupMap[key])
		if grants == nil {
			grants = map[string]any{}
		}
		for _, grant := range group.Databases {
			dbID, ok := databases[grant.Name]
			if !ok {
				return fmt.Errorf("database %q not found", grant.Name)
			}
			payload, err := databaseGrant(ctx, api, dbID, grant)
			if err != nil {
				return err
			}
			grants[fmt.Sprint(dbID)] = payload
		}
		groupMap[key] = grants
	}
	root["groups"] = groupMap
	_, err = api.Put(ctx, "/permissions/graph", root, 0)
	return err
}

func databaseGrant(ctx context.Context, api API, dbID int, grant Grant) (map[string]any, error) {
	if len(grant.Schemas) == 0 {
		switch grant.Access {
		case "write":
			return map[string]any{"native": "write", "schemas": "all"}, nil
		case "none":
			return map[string]any{"schemas": "none"}, nil
		default:
			return map[string]any{"schemas": "all"}, nil
		}
	}
	names, err := tableIDs(ctx, api, dbID)
	if err != nil {
		return nil, err
	}
	schemas := map[string]any{}
	for _, schema := range grant.Schemas {
		if len(schema.Tables) == 0 {
			schemas[schema.Name] = schema.Access
			continue
		}
		tables := map[string]any{}
		for _, table := range schema.Tables {
			id, ok := names[schema.Name+"."+table.Name]
			if !ok {
				id, ok = names[table.Name]
			}
			if !ok {
				return nil, fmt.Errorf("table %s.%s not found", schema.Name, table.Name)
			}
			tables[fmt.Sprint(id)] = table.Access
		}
		schemas[schema.Name] = tables
	}
	out := map[string]any{"schemas": schemas}
	if grant.Access == "write" {
		out["native"] = "write"
	}
	return out, nil
}

func addDatabaseGrants(data any, groups map[int]string, databases map[int]string, tables map[int]tableRef, byName map[string]*Group) {
	root, _ := jsonx.Map(data)
	groupGrants, _ := jsonx.Map(root["groups"])
	for idText, raw := range groupGrants {
		name := groups[mustInt(idText)]
		g := byName[name]
		if g == nil {
			continue
		}
		dbs, _ := jsonx.Map(raw)
		for dbKey, perm := range dbs {
			pm, ok := jsonx.Map(perm)
			if !ok {
				continue
			}
			dbName := databases[mustInt(dbKey)]
			if dbName == "" {
				continue
			}
			grant := Grant{Name: dbName}
			if str(pm["native"]) == "write" {
				grant.Access = "write"
			}
			switch schemas := pm["schemas"].(type) {
			case string:
				if schemas == "none" || schemas == "" || schemas == "blocked" {
					continue
				}
				if grant.Access == "" {
					grant.Access = "all"
				}
			case map[string]any:
				grant.Schemas = schemaGrants(schemas, tables)
				if grant.Access == "" {
					grant.Access = "limited"
				}
			default:
				continue
			}
			g.Databases = append(g.Databases, grant)
		}
	}
}

type tableRef struct {
	Schema string
	Name   string
}

func schemaGrants(schemas map[string]any, tables map[int]tableRef) []SchemaGrant {
	var out []SchemaGrant
	for schema, raw := range schemas {
		switch value := raw.(type) {
		case string:
			out = append(out, SchemaGrant{Name: schema, Access: value})
		case map[string]any:
			sg := SchemaGrant{Name: schema}
			for idText, access := range value {
				ref, ok := tables[mustInt(idText)]
				if !ok {
					continue
				}
				sg.Tables = append(sg.Tables, TableGrant{Name: ref.Name, Access: str(access)})
			}
			out = append(out, sg)
		}
	}
	return out
}

func tableNames(ctx context.Context, api API, databases map[int]string) (map[int]tableRef, error) {
	out := map[int]tableRef{}
	for id := range databases {
		refs, err := loadTables(ctx, api, id)
		if err != nil {
			return nil, err
		}
		for tid, ref := range refs {
			out[tid] = ref
		}
	}
	return out, nil
}

func tableIDs(ctx context.Context, api API, dbID int) (map[string]int, error) {
	refs, err := loadTables(ctx, api, dbID)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for id, ref := range refs {
		out[ref.Name] = id
		out[ref.Schema+"."+ref.Name] = id
	}
	return out, nil
}

func loadTables(ctx context.Context, api API, dbID int) (map[int]tableRef, error) {
	body, err := api.Get(ctx, fmt.Sprintf("/database/%d/metadata", dbID))
	if err != nil {
		return nil, err
	}
	root, _ := jsonx.Map(body)
	listed, _ := jsonx.Slice(root["tables"])
	out := map[int]tableRef{}
	for _, item := range listed {
		m, ok := jsonx.Map(item)
		if !ok {
			continue
		}
		id, ok := jsonx.Int(m["id"])
		name, okName := jsonx.String(m["name"])
		if !ok || !okName {
			continue
		}
		schema, _ := jsonx.String(m["schema"])
		out[id] = tableRef{Schema: schema, Name: name}
	}
	return out, nil
}

func databaseNames(ctx context.Context, api API) (map[int]string, error) {
	ids, err := databaseIDs(ctx, api)
	if err != nil {
		return nil, err
	}
	out := map[int]string{}
	for name, id := range ids {
		out[id] = name
	}
	return out, nil
}

func groupNames(ctx context.Context, api API) (map[int]string, error) {
	items, err := api.List(ctx, "/permissions/group")
	if err != nil {
		return nil, err
	}
	out := map[int]string{}
	for _, item := range items {
		m, ok := jsonx.Map(item)
		if !ok {
			continue
		}
		id, ok := jsonx.Int(m["id"])
		name, okName := jsonx.String(m["name"])
		if ok && okName {
			out[id] = name
		}
	}
	return out, nil
}

func collectionNames(ctx context.Context, api API) (map[int]string, error) {
	ids, err := collectionIDs(ctx, api)
	if err != nil {
		return nil, err
	}
	out := map[int]string{}
	for name, id := range ids {
		out[id] = name
	}
	return out, nil
}

func collectionIDs(ctx context.Context, api API) (map[string]int, error) {
	items, err := api.List(ctx, "/collection")
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, item := range items {
		m, ok := jsonx.Map(item)
		if !ok {
			continue
		}
		id, ok := jsonx.Int(m["id"])
		name, okName := jsonx.String(m["name"])
		if ok && okName {
			out[name] = id
		}
	}
	return out, nil
}

func databaseIDs(ctx context.Context, api API) (map[string]int, error) {
	items, err := api.List(ctx, "/database")
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, item := range items {
		m, ok := jsonx.Map(item)
		if !ok {
			continue
		}
		id, ok := jsonx.Int(m["id"])
		name, okName := jsonx.String(m["name"])
		if ok && okName {
			out[name] = id
		}
	}
	return out, nil
}

func mustInt(s string) int {
	var n int
	fmt.Sscan(s, &n)
	return n
}

func str(v any) string {
	s, _ := jsonx.String(v)
	return s
}
