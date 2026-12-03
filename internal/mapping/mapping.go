// Package mapping renames legacy Metabase tables and columns before id resolution.
package mapping

import (
	"encoding/json"
	"sort"
	"strings"
)

// Set is a dashboard templating profile's rename tables.
type Set struct {
	Tables          map[string]string              `json:"tables"`
	Fields          map[string]string              `json:"fields"`
	ExemptTables    []string                       `json:"exempt_tables"`
	TableFields     map[string]map[string]string   `json:"table_fields"`
	FieldAliases    map[string]map[string][]string `json:"field_aliases"`
	Parameters      map[string]string              `json:"parameters"`
	ParameterLabels map[string]string              `json:"parameter_labels"`
	NativeColumns   map[string]string              `json:"native_columns"`

	exempt map[string]struct{}
}

// Parse loads a mapping document.
func Parse(data []byte) (*Set, error) {
	var s Set
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	s.init()
	return &s, nil
}

// Empty is an identity mapping.
func Empty() *Set {
	s := &Set{}
	s.init()
	return s
}

func (s *Set) init() {
	if s.Tables == nil {
		s.Tables = map[string]string{}
	}
	if s.Fields == nil {
		s.Fields = map[string]string{}
	}
	if s.TableFields == nil {
		s.TableFields = map[string]map[string]string{}
	}
	if s.FieldAliases == nil {
		s.FieldAliases = map[string]map[string][]string{}
	}
	if s.Parameters == nil {
		s.Parameters = map[string]string{}
	}
	if s.ParameterLabels == nil {
		s.ParameterLabels = map[string]string{}
	}
	if s.NativeColumns == nil {
		s.NativeColumns = map[string]string{}
	}
	s.exempt = make(map[string]struct{}, len(s.ExemptTables))
	for _, name := range s.ExemptTables {
		s.exempt[name] = struct{}{}
	}
}

// Table maps a legacy table name. Unknown names pass through.
func (s *Set) Table(old string) string {
	if s == nil || old == "" {
		return old
	}
	name, ok := s.Tables[old]
	if !ok {
		return old
	}
	return name
}

// Field maps a legacy column. Exempt source tables keep the original name.
// A per-table override wins over the global field map when the column is listed there.
func (s *Set) Field(old, sourceTable string) string {
	if s == nil || old == "" {
		return old
	}
	if _, ok := s.exempt[sourceTable]; ok {
		return old
	}
	if overrides, ok := s.TableFields[sourceTable]; ok {
		if renamed, ok := overrides[old]; ok {
			return renamed
		}
	}
	if renamed, ok := s.Fields[old]; ok {
		return renamed
	}
	return old
}

// FieldCandidates is the ordered list of column names to try on one Metabase table.
func (s *Set) FieldCandidates(table, field string) []string {
	seen := map[string]struct{}{}
	var out []string
	add := func(name string) {
		if name == "" {
			return
		}
		if _, ok := seen[name]; ok {
			return
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	add(field)
	if strings.HasPrefix(field, "e.") {
		add(strings.TrimPrefix(field, "e."))
	} else if field != "" {
		add("e." + field)
	}
	if s != nil {
		for _, alt := range s.FieldAliases[table][field] {
			add(alt)
		}
	}
	return out
}

// ParameterSlug remaps a dashboard filter slug or legacy label.
func (s *Set) ParameterSlug(val string) string {
	if s == nil || val == "" {
		return val
	}
	if renamed, ok := s.Parameters[val]; ok {
		return renamed
	}
	return val
}

// ParameterLabel returns the human title for a remapped slug.
func (s *Set) ParameterLabel(slug, legacy string) string {
	if s == nil {
		return legacy
	}
	if label, ok := s.ParameterLabels[slug]; ok {
		return label
	}
	return legacy
}

// TablesByLength returns legacy table names, longest first, so a shorter
// name cannot rewrite a longer one that shares its prefix.
func (s *Set) TablesByLength() []string {
	if s == nil {
		return nil
	}
	names := make([]string, 0, len(s.Tables))
	for name := range s.Tables {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		if len(names[i]) == len(names[j]) {
			return names[i] > names[j]
		}
		return len(names[i]) > len(names[j])
	})
	return names
}
