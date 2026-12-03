// Package subscriptions reads and writes email subscriptions for dashboards.
// Slack channels and webhook tokens are not included.
package subscriptions

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"metabase-templates/internal/jsonx"
)

// File is a subscriptions.yaml document.
type File struct {
	Subscriptions []Subscription `yaml:"subscriptions"`
}

// Subscription emails a dashboard on a schedule. Recipients are email addresses.
type Subscription struct {
	Dashboard  string   `yaml:"dashboard"`
	Schedule   string   `yaml:"schedule"`
	Recipients []string `yaml:"recipients"`
	Send       string   `yaml:"send"`
}

// API is the Metabase surface this package uses.
type API interface {
	Get(ctx context.Context, path string) (any, error)
	Post(ctx context.Context, path string, body any) (any, error)
	Put(ctx context.Context, path string, body any, timeout time.Duration) (any, error)
	List(ctx context.Context, path string) ([]any, error)
}

// Load reads a subscriptions file.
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

// Save writes a subscriptions file.
func Save(path string, file File) error {
	raw, err := yaml.Marshal(file)
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

// Export reads email dashboard notifications and names each dashboard.
func Export(ctx context.Context, api API) (File, error) {
	items, err := api.List(ctx, "/notification")
	if err != nil {
		return File{}, fmt.Errorf("notifications: %w", err)
	}
	names, err := dashboardNames(ctx, api)
	if err != nil {
		return File{}, err
	}
	users, err := userEmails(ctx, api)
	if err != nil {
		return File{}, err
	}
	var out []Subscription
	for _, item := range items {
		m, ok := jsonx.Map(item)
		if !ok || !isDashboardEmail(m) {
			continue
		}
		payload, _ := jsonx.Map(m["payload"])
		dashID, _ := jsonx.Int(payload["dashboard_id"])
		name := names[dashID]
		if name == "" {
			continue
		}
		sub := Subscription{Dashboard: name, Send: "email", Schedule: scheduleOf(m), Recipients: recipientsOf(m, users)}
		out = append(out, sub)
	}
	return File{Subscriptions: out}, nil
}

// Apply creates or updates one email subscription per dashboard name.
// Other subscriptions on that dashboard are left alone.
func Apply(ctx context.Context, api API, file File) error {
	ids, err := dashboardIDs(ctx, api)
	if err != nil {
		return err
	}
	users, err := userIDs(ctx, api)
	if err != nil {
		return err
	}
	existing, err := emailNotifications(ctx, api)
	if err != nil {
		return err
	}
	for _, sub := range file.Subscriptions {
		if sub.Send != "" && sub.Send != "email" {
			return fmt.Errorf("%s: only email subscriptions are supported", sub.Dashboard)
		}
		dashID, ok := ids[sub.Dashboard]
		if !ok {
			return fmt.Errorf("dashboard %q not found", sub.Dashboard)
		}
		schedule, err := parseSchedule(sub.Schedule)
		if err != nil {
			return fmt.Errorf("%s: %w", sub.Dashboard, err)
		}
		recipients := make([]any, 0, len(sub.Recipients))
		for _, email := range sub.Recipients {
			if id, ok := users[email]; ok {
				recipients = append(recipients, map[string]any{
					"type": "notification-recipient/user", "user_id": id,
				})
				continue
			}
			recipients = append(recipients, map[string]any{
				"type":    "notification-recipient/raw-value",
				"details": map[string]any{"value": email},
			})
		}
		body := map[string]any{
			"payload_type": "notification/dashboard",
			"payload":      map[string]any{"dashboard_id": dashID},
			"handlers": []any{map[string]any{
				"channel_type": "channel/email",
				"recipients":   recipients,
				"schedule":     schedule,
			}},
		}
		if id, ok := existing[dashID]; ok {
			if _, err := api.Put(ctx, fmt.Sprintf("/notification/%d", id), body, 0); err != nil {
				return fmt.Errorf("%s: %w", sub.Dashboard, err)
			}
			continue
		}
		if _, err := api.Post(ctx, "/notification", body); err != nil {
			return fmt.Errorf("%s: %w", sub.Dashboard, err)
		}
	}
	return nil
}

func parseSchedule(spec string) (map[string]any, error) {
	fields := strings.Fields(spec)
	if len(fields) == 6 {
		fields = fields[1:]
	}
	if len(fields) != 5 {
		return nil, fmt.Errorf("schedule %q must be a 5-field cron expression", spec)
	}
	hour, err := strconv.Atoi(fields[1])
	if err != nil {
		return nil, fmt.Errorf("schedule hour %q", fields[1])
	}
	out := map[string]any{"schedule_hour": hour}
	if fields[4] == "*" {
		out["schedule_type"] = "daily"
		return out, nil
	}
	day, ok := weekday[fields[4]]
	if !ok {
		return nil, fmt.Errorf("schedule weekday %q", fields[4])
	}
	out["schedule_type"] = "weekly"
	out["schedule_day"] = day
	return out, nil
}

var weekday = map[string]string{
	"0": "sun", "7": "sun", "1": "mon", "2": "tue", "3": "wed", "4": "thu", "5": "fri", "6": "sat",
	"sun": "sun", "mon": "mon", "tue": "tue", "wed": "wed", "thu": "thu", "fri": "fri", "sat": "sat",
}

func scheduleOf(notification map[string]any) string {
	handlers, _ := jsonx.Slice(notification["handlers"])
	for _, handler := range handlers {
		hm, ok := jsonx.Map(handler)
		if !ok {
			continue
		}
		schedule, _ := jsonx.Map(hm["schedule"])
		hour, _ := jsonx.Int(schedule["schedule_hour"])
		if str(schedule["schedule_type"]) == "weekly" {
			return fmt.Sprintf("0 %d * * %s", hour, cronDay(str(schedule["schedule_day"])))
		}
		return fmt.Sprintf("0 %d * * *", hour)
	}
	return "0 8 * * *"
}

func cronDay(day string) string {
	for cron, name := range weekday {
		if name == day && len(cron) == 1 && cron != "7" {
			return cron
		}
	}
	return "1"
}

func recipientsOf(notification map[string]any, users map[int]string) []string {
	var out []string
	handlers, _ := jsonx.Slice(notification["handlers"])
	for _, handler := range handlers {
		hm, ok := jsonx.Map(handler)
		if !ok {
			continue
		}
		recipients, _ := jsonx.Slice(hm["recipients"])
		for _, recipient := range recipients {
			rm, ok := jsonx.Map(recipient)
			if !ok {
				continue
			}
			if email := str(rm["email"]); email != "" {
				out = append(out, email)
				continue
			}
			if id, ok := jsonx.Int(rm["user_id"]); ok {
				if email := users[id]; email != "" {
					out = append(out, email)
				}
			}
			if details, ok := jsonx.Map(rm["details"]); ok {
				if email := str(details["value"]); email != "" {
					out = append(out, email)
				}
			}
		}
	}
	return out
}

func isDashboardEmail(m map[string]any) bool {
	if !strings.Contains(str(m["payload_type"]), "dashboard") {
		return false
	}
	handlers, _ := jsonx.Slice(m["handlers"])
	for _, handler := range handlers {
		hm, ok := jsonx.Map(handler)
		if ok && strings.Contains(str(hm["channel_type"]), "email") {
			return true
		}
	}
	return false
}

func emailNotifications(ctx context.Context, api API) (map[int]int, error) {
	items, err := api.List(ctx, "/notification")
	if err != nil {
		return nil, err
	}
	out := map[int]int{}
	for _, item := range items {
		m, ok := jsonx.Map(item)
		if !ok || !isDashboardEmail(m) {
			continue
		}
		payload, _ := jsonx.Map(m["payload"])
		dashID, ok := jsonx.Int(payload["dashboard_id"])
		id, okID := jsonx.Int(m["id"])
		if ok && okID {
			out[dashID] = id
		}
	}
	return out, nil
}

func dashboardNames(ctx context.Context, api API) (map[int]string, error) {
	ids, err := dashboardIDs(ctx, api)
	if err != nil {
		return nil, err
	}
	out := map[int]string{}
	for name, id := range ids {
		out[id] = name
	}
	return out, nil
}

func dashboardIDs(ctx context.Context, api API) (map[string]int, error) {
	items, err := api.List(ctx, "/dashboard")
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

func userEmails(ctx context.Context, api API) (map[int]string, error) {
	ids, err := userIDs(ctx, api)
	if err != nil {
		return nil, err
	}
	out := map[int]string{}
	for email, id := range ids {
		out[id] = email
	}
	return out, nil
}

func userIDs(ctx context.Context, api API) (map[string]int, error) {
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
		id, ok := jsonx.Int(m["id"])
		email, okEmail := jsonx.String(m["email"])
		if ok && okEmail {
			out[email] = id
		}
	}
	return out, nil
}

func str(v any) string {
	s, _ := jsonx.String(v)
	return s
}
