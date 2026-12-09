/*
Copyright (C) 2026 Yukthi Systems Private Limited

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU General Public License version 3
as published by the Free Software Foundation.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
GNU General Public License for more details.

You should have received a copy of the GNU General Public License
version 3 along with this program. If not, see
<https://www.gnu.org/licenses/>.
*/

package config

import (
	"strings"
	"testing"
	"time"

	"github.com/Yukthi-Systems/YCT-Cleanup-Crons/internal/scheduler"
)

// env returns a getenv function backed by m.
func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

// TestLoadDefaults checks every default when only DATABASE_URL is set.
func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(map[string]string{"DATABASE_URL": "postgres://x"}))
	if err != nil {
		t.Fatal(err)
	}
	r := cfg.Retention
	if r.MessageRetentionDays != 90 || r.ConversationRetentionDays != 90 || r.Batch.Size != 5000 || r.Batch.Pause != 100*time.Millisecond {
		t.Errorf("retention defaults: %+v", r)
	}
	if len(cfg.CleanupAt) != 1 || cfg.CleanupAt[0] != (scheduler.Clock{Hour: 4}) || cfg.RunOnStart {
		t.Errorf("schedule defaults: at=%v run_on_start=%v", cfg.CleanupAt, cfg.RunOnStart)
	}
	if cfg.SessionCleanupInterval != time.Hour || cfg.StatusUpdateInterval != 5*time.Minute {
		t.Errorf("interval defaults: sessions=%v status=%v", cfg.SessionCleanupInterval, cfg.StatusUpdateInterval)
	}
	if cfg.Status.OnlineWindow != 5*time.Minute || cfg.Status.AwayWindow != time.Hour || cfg.Status.Batch.Size != 5000 {
		t.Errorf("status defaults: %+v", cfg.Status)
	}
}

// TestLoadOverrides checks that every variable is read.
func TestLoadOverrides(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		"DATABASE_URL":                "postgres://x",
		"MESSAGE_RETENTION_DAYS":      "30",
		"CONVERSATION_RETENTION_DAYS": " 180 ",
		"CLEANUP_BATCH_SIZE":          "1000",
		"CLEANUP_BATCH_PAUSE":         "0s",
		"CLEANUP_AT":                  "16:30,04:00",
		"RUN_ON_START":                "true",
		"SESSION_CLEANUP_INTERVAL":    "0",
		"STATUS_UPDATE_INTERVAL":      "2m",
		"STATUS_ONLINE_WINDOW":        "2m",
		"STATUS_AWAY_WINDOW":          "30m",
	}))
	if err != nil {
		t.Fatal(err)
	}
	r := cfg.Retention
	if r.MessageRetentionDays != 30 || r.ConversationRetentionDays != 180 || r.Batch.Size != 1000 || r.Batch.Pause != 0 {
		t.Errorf("overrides: %+v", r)
	}
	if len(cfg.CleanupAt) != 2 || cfg.CleanupAt[0] != (scheduler.Clock{Hour: 4}) ||
		cfg.CleanupAt[1] != (scheduler.Clock{Hour: 16, Minute: 30}) || !cfg.RunOnStart {
		t.Errorf("schedule: at=%v run_on_start=%v", cfg.CleanupAt, cfg.RunOnStart)
	}
	if cfg.SessionCleanupInterval != 0 || cfg.StatusUpdateInterval != 2*time.Minute {
		t.Errorf("intervals: sessions=%v status=%v", cfg.SessionCleanupInterval, cfg.StatusUpdateInterval)
	}
	if cfg.Status.OnlineWindow != 2*time.Minute || cfg.Status.AwayWindow != 30*time.Minute {
		t.Errorf("status windows: %+v", cfg.Status)
	}
}

// TestLoadRejectsBadValues checks that malformed values are errors, not
// silently replaced by defaults, and that all errors are reported at once.
func TestLoadRejectsBadValues(t *testing.T) {
	cases := map[string]map[string]string{
		"missing DATABASE_URL":  {},
		"zero retention":        {"MESSAGE_RETENTION_DAYS": "0"},
		"negative retention":    {"CONVERSATION_RETENTION_DAYS": "-5"},
		"non-numeric retention": {"MESSAGE_RETENTION_DAYS": "90d"},
		"zero batch":            {"CLEANUP_BATCH_SIZE": "0"},
		"bad pause":             {"CLEANUP_BATCH_PAUSE": "soon"},
		"bad time":              {"CLEANUP_AT": "25:00"},
		"bad bool":              {"RUN_ON_START": "maybe"},
		"interval too short":    {"STATUS_UPDATE_INTERVAL": "5s"},
		"bad interval":          {"SESSION_CLEANUP_INTERVAL": "hourly"},
		"negative interval":     {"SESSION_CLEANUP_INTERVAL": "-1h"},
		"online >= away":        {"STATUS_ONLINE_WINDOW": "1h", "STATUS_AWAY_WINDOW": "1h"},
		"zero online window":    {"STATUS_ONLINE_WINDOW": "0s"},
	}
	for name, vars := range cases {
		if name != "missing DATABASE_URL" {
			vars["DATABASE_URL"] = "postgres://x"
		}
		if _, err := Load(env(vars)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}

	_, err := Load(env(map[string]string{"MESSAGE_RETENTION_DAYS": "x"}))
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL") || !strings.Contains(err.Error(), "MESSAGE_RETENTION_DAYS") {
		t.Errorf("want both errors, got %v", err)
	}
}
