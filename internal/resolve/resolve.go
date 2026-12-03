// Package resolve replaces {{database}}, {{table:name}}, and {{field:table.col}}
// placeholders with ids from a target Metabase database.
package resolve

import (
	"fmt"
	"strings"

	"metabase-templates/internal/jsonx"
	"metabase-templates/internal/mapping"
	"metabase-templates/internal/metabase"
)

// Mode controls what happens when a placeholder cannot be resolved.
type Mode int

const (
	// Strict fails the whole value. Use this for a card query.
	Strict Mode = iota
	// Lenient keeps the original node and records a warning. Use this for
	// visualization settings, where one stale column should not drop the card.
	Lenient
)

// Ctx is the resolution environment for one card.
type Ctx struct {
	DBID     int
	Meta     *metabase.Metadata
	Maps     *mapping.Set
	CardName string
	CardIDs  map[int]int
	Mode     Mode

	// RewriteSQL rewrites native query text before it is stored.
	// Nil leaves the SQL unchanged.
	RewriteSQL func(sql string) string

	// EngagementSources are source-table placeholders that should stamp
	// lookup-join field refs with LookupJoinAlias.
	EngagementSources map[string]struct{}
	LookupJoinAlias   string
	LookupTable       string

	Warnings []string

	inEngagement bool
}

// Unresolved is a placeholder that is not in the target schema.
type Unresolved struct {
	Card   string
	Kind   string
	Raw    string
	Mapped string
}

func (e *Unresolved) Error() string {
	return fmt.Sprintf("%s: %s %s (mapped to %s) not in target schema", e.Card, e.Kind, e.Raw, e.Mapped)
}

// Apply walks a JSON value and substitutes placeholders.
func Apply(v any, ctx *Ctx) (any, error) {
	if ctx.Maps == nil {
		ctx.Maps = mapping.Empty()
	}
	if ctx.CardIDs == nil {
		ctx.CardIDs = map[int]int{}
	}
	return apply(v, ctx)
}

func apply(v any, ctx *Ctx) (any, error) {
	switch t := v.(type) {
	case []any:
		return applySlice(t, ctx)
	case map[string]any:
		return applyMap(t, ctx)
	default:
		return v, nil
	}
}

func applySlice(in []any, ctx *Ctx) (any, error) {
	if len(in) >= 2 && strOf(in[0]) == "field-id" {
		if placeholder, ok := jsonx.String(in[1]); ok && strings.HasPrefix(placeholder, "{{field:") {
			id, err := resolvePlaceholder(placeholder, ctx)
			if err != nil {
				if ctx.Mode == Lenient {
					ctx.Warnings = append(ctx.Warnings, err.Error())
					return in, nil
				}
				return nil, err
			}
			out := append([]any(nil), in...)
			out[1] = id
			return out, nil
		}
	}
	if len(in) >= 3 && strOf(in[0]) == "metric" {
		if placeholder, ok := jsonx.String(in[2]); ok && strings.HasPrefix(placeholder, "{{card:") {
			id, ok := cardRef(placeholder)
			if !ok {
				return nil, &Unresolved{Card: ctx.CardName, Kind: "card", Raw: placeholder, Mapped: placeholder}
			}
			next, found := ctx.CardIDs[id]
			if !found {
				err := &Unresolved{Card: ctx.CardName, Kind: "card", Raw: placeholder, Mapped: fmt.Sprintf("card %d", id)}
				if ctx.Mode == Lenient {
					ctx.Warnings = append(ctx.Warnings, err.Error())
					return in, nil
				}
				return nil, err
			}
			out := append([]any(nil), in...)
			out[2] = next
			return applySlice(out, ctx)
		}
	}
	if field, idx, ok := fieldPlaceholder(in); ok {
		resolved, err := resolveFieldClause(in, idx, field, ctx)
		if err != nil {
			if ctx.Mode == Lenient {
				ctx.Warnings = append(ctx.Warnings, err.Error())
				return in, nil
			}
			return nil, err
		}
		return applySlice(resolved, ctx)
	}
	out := make([]any, len(in))
	for i, item := range in {
		if item == nil {
			out[i] = nil
			continue
		}
		next, err := apply(item, ctx)
		if err != nil {
			return nil, err
		}
		out[i] = next
	}
	return out, nil
}

func fieldPlaceholder(in []any) (string, int, bool) {
	if len(in) < 2 {
		return "", 0, false
	}
	head, _ := jsonx.String(in[0])
	if head != "field" {
		return "", 0, false
	}
	if s, ok := jsonx.String(in[1]); ok && strings.HasPrefix(s, "{{field:") {
		return s, 1, true
	}
	if len(in) >= 3 {
		if s, ok := jsonx.String(in[2]); ok && strings.HasPrefix(s, "{{field:") {
			return s, 2, true
		}
	}
	return "", 0, false
}

func resolvePlaceholder(placeholder string, ctx *Ctx) (int, error) {
	raw := strings.TrimSuffix(strings.TrimPrefix(placeholder, "{{field:"), "}}")
	source, column := splitRef(raw)
	table := ctx.Maps.Table(source)
	field := ctx.Maps.Field(column, source)
	id, ok := ctx.Meta.LookupField(table, ctx.Maps.FieldCandidates(table, field))
	if !ok {
		return 0, &Unresolved{
			Card:   ctx.CardName,
			Kind:   "field",
			Raw:    raw,
			Mapped: table + "." + field,
		}
	}
	return id, nil
}

func resolveFieldClause(in []any, idx int, placeholder string, ctx *Ctx) ([]any, error) {
	id, err := resolvePlaceholder(placeholder, ctx)
	if err != nil {
		return nil, err
	}
	raw := strings.TrimSuffix(strings.TrimPrefix(placeholder, "{{field:"), "}}")
	source, _ := splitRef(raw)
	table := ctx.Maps.Table(source)
	out := append([]any(nil), in...)
	out[idx] = id
	if ctx.inEngagement && table == ctx.LookupTable && ctx.LookupJoinAlias != "" && idx >= 1 {
		if opts, ok := jsonx.Map(out[idx-1]); ok {
			cloned, _ := jsonx.Map(jsonx.Clone(opts))
			if cloned == nil {
				cloned = map[string]any{}
			}
			cloned["join-alias"] = ctx.LookupJoinAlias
			out[idx-1] = cloned
		}
	}
	return out, nil
}

func splitRef(raw string) (table, field string) {
	table, field, ok := strings.Cut(raw, ".")
	if !ok {
		return "", raw
	}
	return table, field
}

func applyMap(in map[string]any, ctx *Ctx) (any, error) {
	prev := ctx.inEngagement
	if isEngagementStage(in, ctx) {
		ctx.inEngagement = true
	}
	defer func() { ctx.inEngagement = prev }()

	out := make(map[string]any, len(in))
	for k, v := range in {
		switch {
		case k == "native" && isString(v):
			sql, _ := jsonx.String(v)
			if ctx.RewriteSQL != nil {
				sql = ctx.RewriteSQL(sql)
			}
			out[k] = sql
		case k == "native":
			nested, ok := jsonx.Map(v)
			if !ok {
				next, err := apply(v, ctx)
				if err != nil {
					return nil, err
				}
				out[k] = next
				break
			}
			resolved, err := apply(nested, ctx)
			if err != nil {
				return nil, err
			}
			rm, _ := jsonx.Map(resolved)
			if q, ok := jsonx.String(rm["query"]); ok && ctx.RewriteSQL != nil {
				rm["query"] = ctx.RewriteSQL(q)
			}
			out[k] = rm
		case (k == "source-table" || k == "table_id") && isString(v):
			s, _ := jsonx.String(v)
			if strings.HasPrefix(s, "{{table:") {
				raw := strings.TrimSuffix(strings.TrimPrefix(s, "{{table:"), "}}")
				name := ctx.Maps.Table(raw)
				entry, ok := ctx.Meta.Tables[name]
				if !ok {
					err := &Unresolved{Card: ctx.CardName, Kind: "table", Raw: raw, Mapped: name}
					if ctx.Mode == Lenient {
						ctx.Warnings = append(ctx.Warnings, err.Error())
						out[k] = v
						break
					}
					return nil, err
				}
				out[k] = entry.ID
				break
			}
			out[k] = v
		case k == "source-card":
			if id, ok := jsonx.Int(v); ok {
				if next, ok := ctx.CardIDs[id]; ok {
					out[k] = next
				} else {
					out[k] = id
				}
				break
			}
			out[k] = v
		case k == "values_source_config":
			// A dashboard filter that takes its drop-down from a saved question names that card here. The card id in the template is
			// the original one, so it is mapped to the id the card was given on this instance.
			cfg, ok := jsonx.Map(v)
			if !ok {
				out[k] = v
				break
			}
			next := make(map[string]any, len(cfg))
			for ck, cv := range cfg {
				if ck == "card_id" {
					if id, ok := jsonx.Int(cv); ok {
						if mapped, ok := ctx.CardIDs[id]; ok {
							next[ck] = mapped
							continue
						}
					}
				}
				resolved, err := apply(cv, ctx)
				if err != nil {
					return nil, err
				}
				next[ck] = resolved
			}
			out[k] = next
		case k == "source-field":
			if s, ok := jsonx.String(v); ok && strings.HasPrefix(s, "{{field:") {
				id, err := resolvePlaceholder(s, ctx)
				if err != nil {
					if ctx.Mode == Lenient {
						ctx.Warnings = append(ctx.Warnings, err.Error())
						out[k] = v
						break
					}
					return nil, err
				}
				out[k] = id
				break
			}
			out[k] = v
		case (k == "database" || k == "database_id") && (isDatabasePlaceholder(v) || isInt(v)):
			out[k] = ctx.DBID
		case k == "sourceId":
			s, ok := jsonx.String(v)
			if ok && strings.HasPrefix(s, "card:") {
				var old int
				if _, err := fmt.Sscan(strings.TrimPrefix(s, "card:"), &old); err == nil {
					if next, ok := ctx.CardIDs[old]; ok {
						out[k] = fmt.Sprintf("card:%d", next)
						break
					}
				}
			}
			out[k] = v
		default:
			if v == nil {
				out[k] = nil
				continue
			}
			next, err := apply(v, ctx)
			if err != nil {
				return nil, err
			}
			out[k] = next
		}
	}
	return out, nil
}

func isEngagementStage(m map[string]any, ctx *Ctx) bool {
	if len(ctx.EngagementSources) == 0 {
		return false
	}
	lib, _ := jsonx.String(m["lib/type"])
	if lib != "mbql.stage/mbql" {
		return false
	}
	src, _ := jsonx.String(m["source-table"])
	_, ok := ctx.EngagementSources[src]
	return ok
}

func isString(v any) bool {
	_, ok := jsonx.String(v)
	return ok
}

func isInt(v any) bool {
	_, ok := jsonx.Int(v)
	return ok
}

func strOf(v any) string {
	s, _ := jsonx.String(v)
	return s
}

func isDatabasePlaceholder(v any) bool {
	s, ok := jsonx.String(v)
	return ok && s == "{{database}}"
}

// Templatize replaces concrete field and table ids with placeholders.
// tableMeta is keyed by Metabase table id.
func Templatize(v any, dbID int, tables map[int]TableRef) any {
	switch t := v.(type) {
	case []any:
		if len(t) >= 2 {
			if head, ok := jsonx.String(t[0]); ok && head == "field" {
				if id, idx, ok := fieldID(t); ok {
					if ref, ok := findField(tables, id); ok {
						out := append([]any(nil), t...)
						out[idx] = "{{field:" + ref + "}}"
						t = out
					}
				}
			}
			// Metabase before the MBQL lib rewrite stored columns as ["field-id", 123].
			if head, ok := jsonx.String(t[0]); ok && head == "metric" && len(t) >= 3 {
				if id, ok := jsonx.Int(t[2]); ok {
					t = append([]any(nil), t...)
					t[2] = fmt.Sprintf("{{card:%d}}", id)
				}
			}
			if head, ok := jsonx.String(t[0]); ok && head == "field-id" && len(t) >= 2 {
				if id, ok := jsonx.Int(t[1]); ok {
					if ref, ok := findField(tables, id); ok {
						t = append([]any(nil), t...)
						t[1] = "{{field:" + ref + "}}"
					}
				}
			}
		}
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = Templatize(item, dbID, tables)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, child := range t {
			if k == "source-field" && isInt(child) {
				id, _ := jsonx.Int(child)
				if ref, ok := findField(tables, id); ok {
					out[k] = "{{field:" + ref + "}}"
					continue
				}
			}
			if (k == "source-table" || k == "table_id") && isInt(child) {
				id, _ := jsonx.Int(child)
				if ref, ok := tables[id]; ok {
					out[k] = "{{table:" + ref.Name + "}}"
					continue
				}
			}
			if (k == "database" || k == "database_id") && isInt(child) {
				id, _ := jsonx.Int(child)
				if id == dbID {
					out[k] = "{{database}}"
					continue
				}
			}
			out[k] = Templatize(child, dbID, tables)
		}
		return out
	default:
		return v
	}
}

// TableRef is a source-database table used while exporting templates.
type TableRef struct {
	Name   string
	Fields map[int]string
}

func fieldID(in []any) (int, int, bool) {
	if id, ok := jsonx.Int(in[1]); ok {
		return id, 1, true
	}
	if len(in) >= 3 {
		if id, ok := jsonx.Int(in[2]); ok {
			return id, 2, true
		}
	}
	return 0, 0, false
}

func cardRef(placeholder string) (int, bool) {
	raw := strings.TrimSuffix(strings.TrimPrefix(placeholder, "{{card:"), "}}")
	var id int
	if _, err := fmt.Sscan(raw, &id); err != nil {
		return 0, false
	}
	return id, true
}

func findField(tables map[int]TableRef, fieldID int) (string, bool) {
	for _, table := range tables {
		if name, ok := table.Fields[fieldID]; ok {
			return table.Name + "." + name, true
		}
	}
	return "", false
}
