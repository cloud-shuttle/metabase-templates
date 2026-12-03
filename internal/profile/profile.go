// Package profile is the optional rewrite applied before placeholder resolution.
// The identity profile templates a dashboard onto the same column names.
package profile

import (
	"metabase-templates/internal/mapping"
	"metabase-templates/internal/metabase"
)

// Profile rewrites MBQL and SQL for one migration.
type Profile struct {
	Name        string
	Maps        *mapping.Set
	Query       func(query any, cardName string) any
	SQL         func(sql string, meta *metabase.Metadata) string
	Params      func(params any, dashboardName string) any
	Viz         func(vs any, query any) any
	Engage      map[string]struct{}
	LookupAlias string
	LookupTable string
}

// Identity resolves placeholders and does not rename columns.
func Identity() *Profile {
	return &Profile{Name: "identity", Maps: mapping.Empty()}
}

// PatchQuery runs the profile query rewrite.
func (p *Profile) PatchQuery(query any, cardName string) any {
	if p == nil || p.Query == nil || query == nil {
		return query
	}
	return p.Query(query, cardName)
}

// RewriteSQL runs the profile native SQL rewrite.
func (p *Profile) RewriteSQL(sql string, meta *metabase.Metadata) string {
	if p == nil || p.SQL == nil {
		return sql
	}
	return p.SQL(sql, meta)
}

// PatchParams runs the profile dashboard-parameter rewrite.
func (p *Profile) PatchParams(params any, dashboardName string) any {
	if p == nil || p.Params == nil {
		return params
	}
	return p.Params(params, dashboardName)
}

// PatchViz runs the profile visualization rewrite.
func (p *Profile) PatchViz(vs any, query any) any {
	if p == nil || p.Viz == nil || vs == nil {
		return vs
	}
	return p.Viz(vs, query)
}
