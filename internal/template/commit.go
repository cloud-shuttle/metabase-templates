package template

import (
	"context"
	"fmt"
	"time"

	"metabase-templates/internal/check"
)

// Commit records the ids from a successful apply, then runs the dashboard's tiles.
// A query failure returns an error after the ids are saved, so the next apply updates
// the same dashboard.
func Commit(ctx context.Context, api check.API, dir string, state State, dashboardName string, timeout time.Duration) error {
	if err := SaveState(dir, state); err != nil {
		return err
	}
	if state.DashboardID == 0 {
		return nil
	}
	report, err := check.Dashboard(ctx, api, state.DashboardID, dashboardName, timeout)
	if err != nil {
		return err
	}
	if n := report.Summary()[check.QueryFail]; n > 0 {
		return fmt.Errorf("%d tile(s) failed", n)
	}
	return nil
}
