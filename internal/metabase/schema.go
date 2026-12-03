package metabase

import (
	"fmt"
	"os"

	"metabase-templates/internal/jsonx"
)

// LoadSchema reads an offline schema file.
// Each table is {"id": n, "fields": ["col"] } or {"id": n, "fields": {"col": id}}.
func LoadSchema(path string) (*Metadata, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	parsed, err := jsonx.Unmarshal(raw)
	if err != nil {
		return nil, err
	}
	root, ok := jsonx.Map(parsed)
	if !ok {
		return nil, fmt.Errorf("%s: schema is not an object", path)
	}
	meta := &Metadata{Tables: map[string]Table{}}
	for name, info := range root {
		im, ok := jsonx.Map(info)
		if !ok {
			continue
		}
		id, _ := jsonx.Int(im["id"])
		fields := map[string]int{}
		switch rawFields := im["fields"].(type) {
		case []any:
			for i, field := range rawFields {
				if n, ok := jsonx.String(field); ok {
					fields[n] = id*1000 + i
				}
			}
		case map[string]any:
			for n, fid := range rawFields {
				if id, ok := jsonx.Int(fid); ok {
					fields[n] = id
				}
			}
		}
		meta.Tables[name] = Table{ID: id, Fields: fields}
	}
	return meta, nil
}
