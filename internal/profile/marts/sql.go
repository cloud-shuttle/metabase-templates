package marts

import (
	"regexp"
	"sort"

	"metabase-templates/internal/mapping"
	"metabase-templates/internal/metabase"
)

// RewriteSQL maps legacy native SQL onto the names in maps.
// Table names are replaced on word boundaries, longest first, so a shorter
// name cannot rewrite a longer one that shares its prefix.
func RewriteSQL(sql string, _ *metabase.Metadata, schema string, maps *mapping.Set) string {
	if sql == "" || maps == nil {
		return sql
	}
	for _, old := range maps.TablesByLength() {
		re := regexp.MustCompile(`\b` + regexp.QuoteMeta(old) + `\b`)
		sql = re.ReplaceAllString(sql, maps.Tables[old])
	}
	type pair struct{ old, new string }
	cols := make([]pair, 0, len(maps.NativeColumns))
	for old, neu := range maps.NativeColumns {
		cols = append(cols, pair{old, neu})
	}
	sort.Slice(cols, func(i, j int) bool {
		if len(cols[i].old) == len(cols[j].old) {
			return cols[i].old > cols[j].old
		}
		return len(cols[i].old) > len(cols[j].old)
	})
	for _, col := range cols {
		re := regexp.MustCompile(`\b` + regexp.QuoteMeta(col.old) + `\b`)
		sql = re.ReplaceAllString(sql, col.new)
	}
	return qualifySchema(sql, schema, maps)
}

func qualifySchema(sql, schema string, maps *mapping.Set) string {
	if schema == "" {
		return sql
	}
	seen := map[string]struct{}{}
	var tables []string
	for _, table := range maps.Tables {
		if _, ok := seen[table]; ok {
			continue
		}
		seen[table] = struct{}{}
		tables = append(tables, table)
	}
	sort.Slice(tables, func(i, j int) bool { return len(tables[i]) > len(tables[j]) })
	for _, table := range tables {
		re := regexp.MustCompile(`(?i)\b(FROM|JOIN)\s+` + regexp.QuoteMeta(table) + `\b`)
		sql = re.ReplaceAllString(sql, "${1} "+schema+"."+table)
	}
	return sql
}
