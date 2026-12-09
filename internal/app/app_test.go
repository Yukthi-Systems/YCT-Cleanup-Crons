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

package app

import (
	"slices"
	"testing"

	"github.com/Yukthi-Systems/YCT-Cleanup-Crons/internal/config"
)

// names returns the job names in entries, in order.
func names(entries []entry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.job.Name
	}
	return out
}

// TestPlanDefaults checks that all three jobs are scheduled by default and
// that the pool is large enough to run them all at once.
func TestPlanDefaults(t *testing.T) {
	cfg, err := config.Load(func(k string) string {
		if k == "DATABASE_URL" {
			return "postgres://x"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	entries := plan(cfg)
	want := []string{"retention", "session-cleanup", "status-update"}
	if got := names(entries); !slices.Equal(got, want) {
		t.Fatalf("jobs = %v; want %v", got, want)
	}
	if entries[0].runOnStart || !entries[1].runOnStart || !entries[2].runOnStart {
		t.Error("retention must wait for its slot by default; interval jobs run at startup")
	}
	if MaxConns < len(entries)+1 {
		t.Errorf("MaxConns = %d is too small for %d concurrent jobs plus a spare", MaxConns, len(entries))
	}
}

// TestPlanDisabledJobs checks that a zero interval disables a job.
func TestPlanDisabledJobs(t *testing.T) {
	cfg, err := config.Load(func(k string) string {
		switch k {
		case "DATABASE_URL":
			return "postgres://x"
		case "SESSION_CLEANUP_INTERVAL", "STATUS_UPDATE_INTERVAL":
			return "0"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := names(plan(cfg)); !slices.Equal(got, []string{"retention"}) {
		t.Fatalf("jobs = %v; want only retention", got)
	}
}
