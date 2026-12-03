// Package people reads and writes Metabase users by email.
// Passwords, session tokens, and invite links are never written.
package people

import (
	"context"
	"fmt"
	"os"
	"sort"
	"time"

	"gopkg.in/yaml.v3"

	"metabase-templates/internal/jsonx"
)

// File is a people.yaml document.
type File struct {
	Users []User `yaml:"users"`
}

// User is one person. Groups are permission-group names.
type User struct {
	Email     string   `yaml:"email"`
	FirstName string   `yaml:"first_name"`
	LastName  string   `yaml:"last_name"`
	Groups    []string `yaml:"groups,omitempty"`
}

// API is the Metabase surface this package uses.
type API interface {
	Get(ctx context.Context, path string) (any, error)
	Post(ctx context.Context, path string, body any) (any, error)
	Put(ctx context.Context, path string, body any, timeout time.Duration) (any, error)
	List(ctx context.Context, path string) ([]any, error)
}

// Load reads a people file.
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

// Save writes a people file.
func Save(path string, file File) error {
	raw, err := yaml.Marshal(file)
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

// Export lists users and the names of their groups.
func Export(ctx context.Context, api API) (File, error) {
	groups, err := groupNames(ctx, api)
	if err != nil {
		return File{}, err
	}
	items, err := api.List(ctx, "/user")
	if err != nil {
		return File{}, err
	}
	var users []User
	for _, item := range items {
		m, ok := jsonx.Map(item)
		if !ok {
			continue
		}
		email, _ := jsonx.String(m["email"])
		if email == "" {
			continue
		}
		memberships, _ := jsonx.Slice(m["user_group_memberships"])
		if memberships == nil {
			if id, ok := jsonx.Int(m["id"]); ok {
				full, err := api.Get(ctx, fmt.Sprintf("/user/%d", id))
				if err != nil {
					return File{}, err
				}
				body, _ := jsonx.Map(full)
				memberships, _ = jsonx.Slice(body["user_group_memberships"])
				if m["first_name"] == nil {
					m = body
				}
			}
		}
		user := User{
			Email:     email,
			FirstName: str(m["first_name"]),
			LastName:  str(m["last_name"]),
		}
		for _, membership := range memberships {
			mm, ok := jsonx.Map(membership)
			if !ok {
				continue
			}
			id, ok := jsonx.Int(mm["id"])
			if !ok {
				continue
			}
			if name := groups[id]; name != "" {
				user.Groups = append(user.Groups, name)
			}
		}
		sort.Strings(user.Groups)
		users = append(users, user)
	}
	sort.Slice(users, func(i, j int) bool { return users[i].Email < users[j].Email })
	return File{Users: users}, nil
}

// Apply invites missing users and updates names and group membership.
// It does not set a password and does not deactivate users missing from the file.
func Apply(ctx context.Context, api API, file File) ([]string, error) {
	groups, err := groupIDs(ctx, api)
	if err != nil {
		return nil, err
	}
	existing, err := usersByEmail(ctx, api)
	if err != nil {
		return nil, err
	}
	var invited []string
	for _, user := range file.Users {
		if user.Email == "" {
			return nil, fmt.Errorf("a user is missing an email")
		}
		membership, err := membershipIDs(user.Groups, groups)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", user.Email, err)
		}
		if allUsers, ok := groups["All Users"]; ok {
			membership = appendID(membership, allUsers)
		}
		body := map[string]any{
			"email":                  user.Email,
			"first_name":             user.FirstName,
			"last_name":              user.LastName,
			"user_group_memberships": membershipMaps(membership),
		}
		if id, ok := existing[user.Email]; ok {
			delete(body, "email")
			if _, err := api.Put(ctx, fmt.Sprintf("/user/%d", id), body, 0); err != nil {
				return nil, fmt.Errorf("%s: %w", user.Email, err)
			}
			continue
		}
		if _, err := api.Post(ctx, "/user", body); err != nil {
			return nil, fmt.Errorf("%s: %w", user.Email, err)
		}
		invited = append(invited, user.Email)
	}
	return invited, nil
}

func membershipIDs(names []string, groups map[string]int) ([]int, error) {
	var ids []int
	for _, name := range names {
		id, ok := groups[name]
		if !ok {
			return nil, fmt.Errorf("group %q does not exist; run access apply first", name)
		}
		ids = appendID(ids, id)
	}
	return ids, nil
}

func membershipMaps(ids []int) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = map[string]any{"id": id}
	}
	return out
}

func appendID(ids []int, id int) []int {
	for _, existing := range ids {
		if existing == id {
			return ids
		}
	}
	return append(ids, id)
}

func usersByEmail(ctx context.Context, api API) (map[string]int, error) {
	items, err := api.List(ctx, "/user")
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, item := range items {
		m, ok := jsonx.Map(item)
		if !ok {
			continue
		}
		email, _ := jsonx.String(m["email"])
		id, ok := jsonx.Int(m["id"])
		if email != "" && ok {
			out[email] = id
		}
	}
	return out, nil
}

func groupNames(ctx context.Context, api API) (map[int]string, error) {
	ids, err := groupIDs(ctx, api)
	if err != nil {
		return nil, err
	}
	out := map[int]string{}
	for name, id := range ids {
		out[id] = name
	}
	return out, nil
}

func groupIDs(ctx context.Context, api API) (map[string]int, error) {
	items, err := api.List(ctx, "/permissions/group")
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

func str(v any) string {
	s, _ := jsonx.String(v)
	return s
}
