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

// Package app connects the configured jobs to their schedules and runs
// them until shutdown.
//
// Each job gets its own scheduler loop, so a long retention run never
// delays the status update. A run that fails or panics is logged with
// "alert": true and never stops the service.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yukthi-Systems/YCT-Cleanup-Crons/internal/config"
	"github.com/Yukthi-Systems/YCT-Cleanup-Crons/internal/jobs"
	"github.com/Yukthi-Systems/YCT-Cleanup-Crons/internal/scheduler"
)

// MaxConns is the connection pool size the service needs: one connection
// per job that can run at the same time, plus one spare.
const MaxConns = 4

// An entry is a job together with its schedule.
type entry struct {
	job        jobs.Job
	next       scheduler.NextFunc
	runOnStart bool
	schedule   string // human-readable, for the logs
}

// plan returns the enabled jobs and their schedules for cfg. The retention
// job is always enabled; the interval jobs are enabled when their interval
// is not zero and always run once at startup.
func plan(cfg config.Config) []entry {
	entries := []entry{{
		job:        jobs.Retention(cfg.Retention),
		next:       scheduler.Daily(cfg.CleanupAt),
		runOnStart: cfg.RunOnStart,
		schedule:   fmt.Sprintf("daily at %v", cfg.CleanupAt),
	}}
	if d := cfg.SessionCleanupInterval; d > 0 {
		entries = append(entries, entry{jobs.SessionCleanup(cfg.Batch), scheduler.Every(d), true, "every " + d.String()})
	}
	if d := cfg.StatusUpdateInterval; d > 0 {
		entries = append(entries, entry{jobs.StatusUpdate(cfg.Status), scheduler.Every(d), true, "every " + d.String()})
	}
	return entries
}

// Run starts every enabled job on its schedule and blocks until ctx is
// canceled and all jobs have returned.
func Run(ctx context.Context, cfg config.Config, pool *pgxpool.Pool) {
	var wg sync.WaitGroup
	for _, e := range plan(cfg) {
		slog.Info("Job scheduled", "job", e.job.Name, "schedule", e.schedule, "run_on_start", e.runOnStart)
		wg.Go(func() {
			scheduler.Run(ctx, e.job.Name, e.next, e.runOnStart, func(ctx context.Context) {
				runJob(ctx, pool, e.job)
			})
		})
	}
	wg.Wait()
}

// runJob runs job once and logs a one-line summary with its row counts. It
// recovers from panics, so a failing run can never stop the service.
func runJob(ctx context.Context, pool *pgxpool.Pool, job jobs.Job) {
	start := time.Now()
	defer func() {
		if r := recover(); r != nil {
			slog.Error("Job panicked", "job", job.Name, "panic", fmt.Sprint(r), "stack", string(debug.Stack()), "alert", true)
		}
	}()

	res := job.Run(ctx, pool)
	if res.Skipped {
		slog.Warn("Job skipped: another instance holds its lock", "job", job.Name)
		return
	}

	attrs := []any{"job", job.Name}
	for _, k := range job.Keys() {
		attrs = append(attrs, k, res.Counts[k])
	}
	attrs = append(attrs, "duration", time.Since(start).Round(time.Millisecond).String())

	if res.Failed() {
		failed := make([]string, 0, len(res.Errors))
		for step, err := range res.Errors {
			failed = append(failed, step+": "+err.Error())
		}
		slog.Error("Job finished with errors", append(attrs, "failed_steps", failed, "alert", true)...)
		return
	}
	slog.Info("Job finished", attrs...)
}
