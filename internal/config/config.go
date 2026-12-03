// Package config resolves which Metabase database and collection a run targets.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// Target is one database, schema, and collection triple.
type Target struct {
	Database   string `json:"database"`
	Schema     string `json:"schema"`
	Collection string `json:"collection"`
}

// File is an optional mbstemplate.json next to the working directory.
type File struct {
	URL     string            `json:"url"`
	Targets map[string]Target `json:"targets"`
}

// Resolved is the effective deploy target for one command.
// URL is empty until METABASE_URL, --url, or the config file sets it.
// There is no built-in host: Cloud and a self-hosted instance are both explicit.
type Resolved struct {
	URL        string
	Name       string
	Database   string
	Schema     string
	Collection string
	APIKey     string
	Session    string
	Username   string
	Password   string
}

// LoadFile reads a config file when path is non-empty and the file exists.
func LoadFile(path string) (File, error) {
	var f File
	if path == "" {
		if _, err := os.Stat("mbtemplate.json"); err == nil {
			path = "mbtemplate.json"
		} else {
			return f, nil
		}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return f, err
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return f, fmt.Errorf("parse %s: %w", path, err)
	}
	return f, nil
}

// Resolve picks URL, database, schema, and collection.
// A named target from the config file wins over individual database and
// collection flags, so a stale shell export cannot mix two environments.
func Resolve(file File, target, url, database, schema, collection string) (Resolved, error) {
	targets := map[string]Target{}
	for k, v := range file.Targets {
		targets[strings.ToLower(k)] = v
	}
	name := strings.ToLower(strings.TrimSpace(target))
	if name == "" {
		name = strings.ToLower(os.Getenv("METABASE_TARGET"))
	}
	out := Resolved{
		URL:        strings.TrimRight(firstNonEmpty(url, os.Getenv("METABASE_URL"), file.URL), "/"),
		Name:       name,
		APIKey:     os.Getenv("METABASE_API_KEY"),
		Session:    os.Getenv("METABASE_SESSION"),
		Username:   firstNonEmpty(os.Getenv("METABASE_USERNAME"), os.Getenv("METABASE_USER")),
		Password:   os.Getenv("METABASE_PASSWORD"),
		Database:   database,
		Schema:     schema,
		Collection: collection,
	}
	if name != "" {
		preset, ok := targets[name]
		if !ok {
			return out, fmt.Errorf("unknown target %q", name)
		}
		out.Database = preset.Database
		out.Schema = preset.Schema
		out.Collection = preset.Collection
		return out, nil
	}
	if out.Database == "" {
		out.Database = os.Getenv("NEW_DATABASE_NAME")
	}
	if out.Schema == "" {
		out.Schema = os.Getenv("CLICKHOUSE_ANALYTICS_SCHEMA")
	}
	if out.Collection == "" {
		out.Collection = os.Getenv("NEW_COLLECTION_NAME")
	}
	return out, nil
}

// RequireEndpoint reports a missing Metabase URL.
func (r Resolved) RequireEndpoint() error {
	if r.URL == "" {
		return fmt.Errorf("set METABASE_URL or --url (http://localhost:3000 for self-hosted Metabase)")
	}
	return nil
}

// RequireDatabase reports a missing database or collection.
// A named --target fills both. A self-hosted run passes --database and --collection,
// or names a target in mbstemplate.json.
func (r Resolved) RequireDatabase() error {
	if r.Database == "" || r.Collection == "" {
		return fmt.Errorf("pass --database and --collection, or --target")
	}
	return nil
}

// RequireDatabaseName reports a missing database. The collection may instead
// come from the template.
func (r Resolved) RequireDatabaseName() error {
	if r.Database == "" {
		return fmt.Errorf("pass --database, or --target")
	}
	return nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
