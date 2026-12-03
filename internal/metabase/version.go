package metabase

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"metabase-templates/internal/jsonx"
)

// Version is a Metabase release. Known is false when the instance did not report one.
type Version struct {
	Major int
	Minor int
	Patch int
	Raw   string
	Known bool
}

// ParseVersion reads tags such as v0.46.6, v0.49.3-SNAPSHOT, and v1.52.1.
func ParseVersion(tag string) (Version, bool) {
	tag = strings.TrimSpace(tag)
	tag = strings.TrimPrefix(tag, "v")
	tag = strings.SplitN(tag, "-", 2)[0]
	parts := strings.Split(tag, ".")
	if len(parts) < 2 {
		return Version{}, false
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return Version{}, false
	}
	patch := 0
	if len(parts) > 2 {
		patch, _ = strconv.Atoi(parts[2])
	}
	return Version{Major: major, Minor: minor, Patch: patch, Raw: tag, Known: true}, true
}

// Before reports whether this release is older than major.minor.
// A 1.x release is newer than every 0.x release.
func (v Version) Before(major, minor int) bool {
	if !v.Known {
		return false
	}
	if v.Major != major {
		return v.Major < major
	}
	return v.Minor < minor
}

// SupportedTemplateVersion accepts an empty tag, or a tag this build can parse.
// A template stamped with an unreadable version is refused rather than applied blind.
func SupportedTemplateVersion(tag string) error {
	if strings.TrimSpace(tag) == "" {
		return nil
	}
	if _, ok := ParseVersion(tag); !ok {
		return fmt.Errorf("template records Metabase version %q, which this build does not recognize", tag)
	}
	return nil
}

// DetectVersion reads /api/session/properties. A failure leaves Known false
// and layout saving tries each dashboard API in turn.
func (c *Client) DetectVersion(ctx context.Context) Version {
	body, err := c.Get(ctx, "/session/properties")
	if err != nil {
		return Version{}
	}
	root, ok := jsonx.Map(body)
	if !ok {
		return Version{}
	}
	version, ok := jsonx.Map(root["version"])
	if !ok {
		return Version{}
	}
	tag, _ := jsonx.String(version["tag"])
	parsed, ok := ParseVersion(tag)
	if !ok {
		return Version{Raw: tag}
	}
	return parsed
}
