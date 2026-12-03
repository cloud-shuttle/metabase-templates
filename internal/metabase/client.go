// Package metabase is a small client for the Metabase REST API.
package metabase

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"metabase-templates/internal/jsonx"
)

// Client talks to one Metabase instance, Cloud or self-hosted.
// Set APIKey or Session. Session is what the open-source app returns from POST /api/session.
type Client struct {
	BaseURL string
	APIKey  string
	Session string
	HTTP    *http.Client
}

// Credentials is how to reach an instance. An API key is used when present.
// Otherwise a session token is used, or username and password are exchanged for one.
type Credentials struct {
	URL      string
	APIKey   string
	Session  string
	Username string
	Password string
}

// Metadata is table name to Metabase table id and field ids.
type Metadata struct {
	Tables map[string]Table
}

// Table is one synced Metabase table.
type Table struct {
	ID     int
	Fields map[string]int
}

// New returns a client. baseURL should not have a trailing slash.
func New(baseURL, apiKey string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		APIKey:  apiKey,
		HTTP:    &http.Client{Timeout: 120 * time.Second},
	}
}

// Connect builds a client and logs in when the only credentials are a username and password.
func Connect(ctx context.Context, cred Credentials) (*Client, error) {
	if cred.URL == "" {
		return nil, fmt.Errorf("Metabase URL is empty")
	}
	client := &Client{
		BaseURL: strings.TrimRight(cred.URL, "/"),
		APIKey:  cred.APIKey,
		Session: cred.Session,
		HTTP:    &http.Client{Timeout: 120 * time.Second},
	}
	if client.APIKey == "" && client.Session == "" {
		if cred.Username == "" || cred.Password == "" {
			return nil, fmt.Errorf("set METABASE_API_KEY, or METABASE_USERNAME and METABASE_PASSWORD")
		}
		token, err := client.Login(ctx, cred.Username, cred.Password)
		if err != nil {
			return nil, err
		}
		client.Session = token
	}
	return client, nil
}

// Login exchanges an email and password for a session token.
// This is the authentication path on self-hosted Metabase, including installs that have not created an API key.
func (c *Client) Login(ctx context.Context, username, password string) (string, error) {
	body, err := c.Post(ctx, "/session", map[string]any{
		"username": username,
		"password": password,
	})
	if err != nil {
		return "", fmt.Errorf("login: %w", err)
	}
	m, _ := jsonx.Map(body)
	token, _ := jsonx.String(m["id"])
	if token == "" {
		return "", fmt.Errorf("login: response had no session id")
	}
	return token, nil
}

// Get fetches a JSON endpoint.
func (c *Client) Get(ctx context.Context, path string) (any, error) {
	return c.do(ctx, http.MethodGet, path, nil, 0)
}

// Post sends JSON and returns the decoded body.
func (c *Client) Post(ctx context.Context, path string, body any) (any, error) {
	return c.do(ctx, http.MethodPost, path, body, 0)
}

// Put sends JSON. timeout overrides the client timeout when non-zero.
func (c *Client) Put(ctx context.Context, path string, body any, timeout time.Duration) (any, error) {
	return c.do(ctx, http.MethodPut, path, body, timeout)
}

func (c *Client) do(ctx context.Context, method, path string, body any, timeout time.Duration) (any, error) {
	var reader io.Reader
	if body != nil {
		raw, err := jsonx.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+"/api"+path, reader)
	if err != nil {
		return nil, err
	}
	if c.APIKey != "" {
		req.Header.Set("x-api-key", c.APIKey)
	}
	if c.Session != "" {
		req.Header.Set("X-Metabase-Session", c.Session)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	httpClient := c.HTTP
	if timeout > 0 {
		httpClient = &http.Client{Timeout: timeout}
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		snippet := string(raw)
		if len(snippet) > 300 {
			snippet = snippet[:300]
		}
		return nil, fmt.Errorf("HTTP %d on %s %s: %s", resp.StatusCode, method, path, snippet)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	return jsonx.Unmarshal(raw)
}

// List follows a paginated Metabase collection. A bare JSON array is returned as-is.
// Self-hosted instances page /api/collection and /api/collection/:id/items, so a single GET drops the rest.
func (c *Client) List(ctx context.Context, path string) ([]any, error) {
	const page = 200
	var all []any
	for offset := 0; ; offset += page {
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		body, err := c.Get(ctx, fmt.Sprintf("%s%slimit=%d&offset=%d", path, sep, page, offset))
		if err != nil {
			return nil, err
		}
		items := Items(body)
		root, isObj := jsonx.Map(body)
		total, hasTotal := 0, false
		if isObj {
			total, hasTotal = jsonx.Int(root["total"])
		}
		if !hasTotal {
			return items, nil
		}
		all = append(all, items...)
		if len(items) == 0 || len(all) >= total {
			return all, nil
		}
	}
}

// Items unwraps a Metabase list payload, which is either an array or {"data": [...]}.
func Items(v any) []any {
	if s, ok := jsonx.Slice(v); ok {
		return s
	}
	m, ok := jsonx.Map(v)
	if !ok {
		return nil
	}
	s, _ := jsonx.Slice(m["data"])
	return s
}

// FindDatabase returns the id of a database by name.
func (c *Client) FindDatabase(ctx context.Context, name string) (int, error) {
	items, err := c.List(ctx, "/database")
	if err != nil {
		return 0, err
	}
	for _, item := range items {
		m, ok := jsonx.Map(item)
		if !ok {
			continue
		}
		n, _ := jsonx.String(m["name"])
		if strings.EqualFold(n, name) {
			id, ok := jsonx.Int(m["id"])
			if !ok {
				return 0, fmt.Errorf("database %q has no id", name)
			}
			return id, nil
		}
	}
	return 0, fmt.Errorf("database %q not found", name)
}

// FindCollection returns a collection id by exact name.
func (c *Client) FindCollection(ctx context.Context, name string) (int, map[string]any, error) {
	items, err := c.List(ctx, "/collection")
	if err != nil {
		return 0, nil, err
	}
	for _, item := range items {
		m, ok := jsonx.Map(item)
		if !ok {
			continue
		}
		n, _ := jsonx.String(m["name"])
		if n == name {
			id, ok := jsonx.Int(m["id"])
			if !ok {
				return 0, nil, fmt.Errorf("collection %q has no id", name)
			}
			return id, m, nil
		}
	}
	return 0, nil, nil
}

// FetchMetadata loads every table and its fields for a database.
// Duplicate table names keep the richer field set.
func (c *Client) FetchMetadata(ctx context.Context, dbID int) (*Metadata, error) {
	body, err := c.Get(ctx, fmt.Sprintf("/database/%d?include=tables", dbID))
	if err != nil {
		return nil, err
	}
	root, ok := jsonx.Map(body)
	if !ok {
		return nil, fmt.Errorf("database metadata was not an object")
	}
	tables, _ := jsonx.Slice(root["tables"])
	if len(tables) == 0 {
		if alt, err := c.Get(ctx, fmt.Sprintf("/database/%d/metadata", dbID)); err == nil {
			if altRoot, ok := jsonx.Map(alt); ok {
				if listed, ok := jsonx.Slice(altRoot["tables"]); ok && len(listed) > 0 {
					return metadataFromEmbedded(listed), nil
				}
			}
		}
	}
	type result struct {
		name   string
		id     int
		fields map[string]int
		err    error
	}
	out := make([]result, len(tables))
	sem := make(chan struct{}, 16)
	var wg sync.WaitGroup
	for i, item := range tables {
		m, ok := jsonx.Map(item)
		if !ok {
			continue
		}
		wg.Add(1)
		go func(i int, m map[string]any) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			id, _ := jsonx.Int(m["id"])
			name, _ := jsonx.String(m["name"])
			fields, err := c.fieldsWithRetry(ctx, id, name)
			out[i] = result{name: name, id: id, fields: fields, err: err}
		}(i, m)
	}
	wg.Wait()
	meta := &Metadata{Tables: map[string]Table{}}
	for _, r := range out {
		if r.name == "" {
			continue
		}
		if r.err != nil {
			fmt.Printf("  warning: metadata for %s: %v\n", r.name, r.err)
		}
		entry := Table{ID: r.id, Fields: r.fields}
		if prev, ok := meta.Tables[r.name]; ok && len(entry.Fields) <= len(prev.Fields) {
			continue
		}
		meta.Tables[r.name] = entry
	}
	return meta, nil
}

func metadataFromEmbedded(tables []any) *Metadata {
	meta := &Metadata{Tables: map[string]Table{}}
	for _, item := range tables {
		m, ok := jsonx.Map(item)
		if !ok {
			continue
		}
		id, _ := jsonx.Int(m["id"])
		name, _ := jsonx.String(m["name"])
		if name == "" {
			continue
		}
		fields := map[string]int{}
		listed, _ := jsonx.Slice(m["fields"])
		for _, field := range listed {
			fm, ok := jsonx.Map(field)
			if !ok {
				continue
			}
			fn, _ := jsonx.String(fm["name"])
			fid, ok := jsonx.Int(fm["id"])
			if fn != "" && ok {
				fields[fn] = fid
			}
		}
		meta.Tables[name] = Table{ID: id, Fields: fields}
	}
	return meta
}

func (c *Client) fieldsWithRetry(ctx context.Context, tableID int, name string) (map[string]int, error) {
	var last error
	for attempt := 0; attempt < 3; attempt++ {
		body, err := c.Get(ctx, fmt.Sprintf("/table/%d/query_metadata", tableID))
		if err != nil {
			last = err
			time.Sleep(time.Second)
			continue
		}
		root, _ := jsonx.Map(body)
		fields, _ := jsonx.Slice(root["fields"])
		out := make(map[string]int, len(fields))
		for _, f := range fields {
			fm, ok := jsonx.Map(f)
			if !ok {
				continue
			}
			fn, _ := jsonx.String(fm["name"])
			id, ok := jsonx.Int(fm["id"])
			if fn != "" && ok {
				out[fn] = id
			}
		}
		return out, nil
	}
	return map[string]int{}, fmt.Errorf("%s (id %d): %w", name, tableID, last)
}

// LookupField resolves a column on one table, trying alias names.
func (m *Metadata) LookupField(table string, candidates []string) (int, bool) {
	if m == nil {
		return 0, false
	}
	entry, ok := m.Tables[table]
	if !ok {
		return 0, false
	}
	for _, name := range candidates {
		if id, ok := entry.Fields[name]; ok {
			return id, true
		}
	}
	return 0, false
}
