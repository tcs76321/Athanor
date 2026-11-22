package ui

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"time"
)

// notificationCounts is the header badge and the notifications page summary.
type notificationCounts struct {
	Pending  int `json:"pending"`
	Reviews  int `json:"reviews"`
	Alarms   int `json:"alarms"`
	Failures int `json:"failures"`
	Total    int `json:"total"`
}

func (u *UI) notificationCounts(r *http.Request) notificationCounts {
	ctx := r.Context()
	var c notificationCounts
	if u.deps.HITL != nil {
		if p, err := u.deps.HITL.Pending(ctx); err == nil {
			c.Pending = len(p)
		}
	}
	if u.deps.Reviews != nil {
		if q, err := u.deps.Reviews.Queue(ctx, 100); err == nil {
			c.Reviews = len(q)
		}
	}
	if n, err := u.read().ActiveAlarmCount(ctx); err == nil {
		c.Alarms = n
	} else {
		slog.Warn("ui: counting alarms", "err", err)
	}
	if n, err := u.read().RecentFailureCount(ctx); err == nil {
		c.Failures = n
	} else {
		slog.Warn("ui: counting recent failures", "err", err)
	}
	c.Total = c.Pending + c.Reviews + c.Alarms + c.Failures
	return c
}

func (u *UI) handleNotificationCount(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(u.notificationCounts(r))
}

func (u *UI) handleNotifications(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := u.notificationCounts(r)
	var pending []string
	if u.deps.HITL != nil {
		if ps, err := u.deps.HITL.Pending(ctx); err == nil {
			now := time.Now()
			for _, p := range ps {
				line := hitlSummary(p.Type, p.Severity, p.ExpiresAt, now)
				if p.JobID != "" {
					line += " · job " + shortID(p.JobID)
				}
				pending = append(pending, line)
			}
		}
	}
	var reviews []string
	if u.deps.Reviews != nil {
		if ids, err := u.deps.Reviews.Queue(ctx, 20); err == nil {
			for _, id := range ids {
				if a, err := u.deps.Artifacts.Get(ctx, id); err == nil {
					reviews = append(reviews, string(a.Kind)+" v"+strconv.Itoa(a.Version)+" · "+shortID(id))
				}
			}
		}
	}
	alarms, err := u.read().ListAlarms(ctx, 20, true)
	if err != nil {
		u.fail(w, err)
		return
	}
	failures, err := u.read().ListFailedJobs(ctx, 20)
	if err != nil {
		u.fail(w, err)
		return
	}
	u.render(w, "Notifications", notificationsBody, map[string]any{
		"Counts": c, "Pending": pending, "Reviews": reviews,
		"Alarms": alarms, "Failures": failures, "CanResolveAlarms": u.deps.Alarms != nil,
	})
}

func shortID(id string) string {
	if len(id) > 12 {
		return id[:8] + "…"
	}
	return id
}
