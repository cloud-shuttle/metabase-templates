package marts

import (
	"metabase-templates/internal/jsonx"
	"metabase-templates/internal/mapping"
)

// PatchParameters remaps dashboard filter slugs from the profile map.
func PatchParameters(params any, _ string, maps *mapping.Set) any {
	list, ok := jsonx.Slice(params)
	if !ok || maps == nil {
		return params
	}
	out := make([]any, len(list))
	for i, item := range list {
		pm, ok := jsonx.Map(item)
		if !ok {
			out[i] = item
			continue
		}
		pm = cloneMap(pm)
		slug := str(pm["slug"])
		next := maps.ParameterSlug(slug)
		if next != slug {
			pm["slug"] = next
			if label := maps.ParameterLabel(next, str(pm["name"])); label != "" {
				pm["name"] = label
			}
		}
		out[i] = pm
	}
	return out
}
