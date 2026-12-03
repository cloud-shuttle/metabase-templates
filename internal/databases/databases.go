// Package databases reads and writes Metabase database connections.
// Passwords stay in the environment named by password_env and are never written to the file.
package databases

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"metabase-templates/internal/jsonx"
)

// File is a databases.yaml document.
type File struct {
	Databases []Database `yaml:"databases"`
}

// Database is one connection. PasswordEnv names the variable that holds the password.
type Database struct {
	Name        string `yaml:"name"`
	Engine      string `yaml:"engine"`
	Host        string `yaml:"host,omitempty"`
	Port        int    `yaml:"port,omitempty"`
	DBName      string `yaml:"dbname,omitempty"`
	User        string `yaml:"user,omitempty"`
	PasswordEnv string `yaml:"password_env,omitempty"`
	File        string `yaml:"file,omitempty"`
}

// API is the Metabase surface this package uses.
type API interface {
	Get(ctx context.Context, path string) (any, error)
	Post(ctx context.Context, path string, body any) (any, error)
	Put(ctx context.Context, path string, body any, timeout time.Duration) (any, error)
	List(ctx context.Context, path string) ([]any, error)
}

// Load reads a databases file.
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

// Save writes a databases file.
func Save(path string, file File) error {
	raw, err := yaml.Marshal(file)
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

// Export writes connection details without passwords.
func Export(ctx context.Context, api API) (File, error) {
	items, err := api.List(ctx, "/database")
	if err != nil {
		return File{}, err
	}
	var out []Database
	for _, item := range items {
		m, ok := jsonx.Map(item)
		if !ok {
			continue
		}
		id, ok := jsonx.Int(m["id"])
		name, _ := jsonx.String(m["name"])
		if !ok || name == "" {
			continue
		}
		full := m
		if details, _ := jsonx.Map(m["details"]); details == nil {
			body, err := api.Get(ctx, fmt.Sprintf("/database/%d", id))
			if err != nil {
				return File{}, err
			}
			if fetched, ok := jsonx.Map(body); ok {
				full = fetched
			}
		}
		engine := str(full["engine"])
		if engine == "h2" && name == "Sample Database" {
			continue
		}
		details, _ := jsonx.Map(full["details"])
		db := Database{Name: name, Engine: engine}
		if engine == "sqlite" {
			db.File = str(details["db"])
		} else {
			db.Host = str(details["host"])
			db.Port, _ = jsonx.Int(details["port"])
			db.DBName = firstString(details, "dbname", "db")
			db.User = firstString(details, "user", "username")
			db.PasswordEnv = envName(name)
		}
		out = append(out, db)
	}
	return File{Databases: out}, nil
}

// Apply creates or updates connections. An empty password variable fails a create
// and is omitted on an update, leaving the stored password in place.
func Apply(ctx context.Context, api API, file File, env func(string) string) error {
	if env == nil {
		env = os.Getenv
	}
	existing, err := databaseIDs(ctx, api)
	if err != nil {
		return err
	}
	for _, db := range file.Databases {
		if db.Name == "" || db.Engine == "" {
			return fmt.Errorf("each database needs a name and an engine")
		}
		details := map[string]any{}
		if db.Engine == "sqlite" {
			if db.File == "" {
				return fmt.Errorf("%s: sqlite connections need a file path", db.Name)
			}
			details["db"] = db.File
		} else {
			details["host"] = db.Host
			if db.Port != 0 {
				details["port"] = db.Port
			}
			details["dbname"] = db.DBName
			details["user"] = db.User
			password := ""
			if db.PasswordEnv != "" {
				password = env(db.PasswordEnv)
			}
			id, updating := existing[db.Name]
			if password == "" && !updating {
				return fmt.Errorf("%s: set %s", db.Name, db.PasswordEnv)
			}
			if password != "" {
				details["password"] = password
			}
			if updating {
				current, err := api.Get(ctx, fmt.Sprintf("/database/%d", id))
				if err != nil {
					return err
				}
				body, _ := jsonx.Map(current)
				old, _ := jsonx.Map(body["details"])
				for key, value := range old {
					if _, ok := details[key]; ok {
						continue
					}
					if isSecretKey(key) {
						continue
					}
					details[key] = value
				}
			}
		}
		payload := map[string]any{"name": db.Name, "engine": db.Engine, "details": details}
		if id, ok := existing[db.Name]; ok {
			if _, err := api.Put(ctx, fmt.Sprintf("/database/%d", id), payload, 0); err != nil {
				return fmt.Errorf("%s: %w", db.Name, err)
			}
			continue
		}
		if _, err := api.Post(ctx, "/database", payload); err != nil {
			return fmt.Errorf("%s: %w", db.Name, err)
		}
	}
	return nil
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

func envName(name string) string {
	re := regexp.MustCompile(`[^A-Za-z0-9]+`)
	clean := strings.Trim(re.ReplaceAllString(strings.ToUpper(name), "_"), "_")
	if clean == "" {
		clean = "DATABASE"
	}
	return clean + "_PASSWORD"
}

func isSecretKey(key string) bool {
	switch strings.ToLower(key) {
	case "password", "pass", "secret", "token", "private-key", "private_key":
		return true
	default:
		return false
	}
}

func firstString(m map[string]any, keys ...string) string {
	for _, key := range keys {
		if s := str(m[key]); s != "" {
			return s
		}
	}
	return ""
}

func str(v any) string {
	s, _ := jsonx.String(v)
	return s
}
