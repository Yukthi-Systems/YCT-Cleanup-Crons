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

// Package scheduler runs a function on a schedule: at fixed times of day
// (Daily) or at a fixed interval (Every).
//
// It has no dependencies outside the standard library. Times of day are
// interpreted in the process's local time zone, which in a container is
// set with the TZ environment variable.
package scheduler

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
)

// maxSleep caps each wait so that Run re-reads the wall clock at least this
// often, which keeps it correct across host suspend, NTP adjustments and
// daylight-saving changes.
const maxSleep = 30 * time.Minute

// A Clock is a time of day with minute precision.
type Clock struct {
	Hour   int // 0-23
	Minute int // 0-59
}

// String returns c in 24-hour "HH:MM" form.
func (c Clock) String() string { return fmt.Sprintf("%02d:%02d", c.Hour, c.Minute) }

// minutes returns the number of minutes from midnight to c.
func (c Clock) minutes() int { return c.Hour*60 + c.Minute }

// ParseClocks parses a comma-separated list of 24-hour "HH:MM" times, such
// as "04:00" or "04:00,16:30". The result is sorted and has no duplicates.
// It returns an error if any element is not a valid time of day.
func ParseClocks(s string) ([]Clock, error) {
	var out []Clock
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		t, err := time.Parse("15:04", part)
		if err != nil {
			return nil, fmt.Errorf("invalid time %q (use HH:MM, e.g. 04:00)", part)
		}
		out = append(out, Clock{Hour: t.Hour(), Minute: t.Minute()})
	}
	slices.SortFunc(out, func(a, b Clock) int { return a.minutes() - b.minutes() })
	return slices.Compact(out), nil
}

// NextAt returns the earliest time strictly after t, in t's location, whose
// time of day is one of at. Because the result is strictly after t, a job
// that finishes within the minute it started is not run a second time.
// NextAt panics if at is empty.
func NextAt(t time.Time, at []Clock) time.Time {
	if len(at) == 0 {
		panic("scheduler: NextAt called with no times of day")
	}
	y, mo, d := t.Date()
	for day := 0; ; day++ {
		for _, c := range at {
			cand := time.Date(y, mo, d+day, c.Hour, c.Minute, 0, 0, t.Location())
			if cand.After(t) {
				return cand
			}
		}
	}
}

// A NextFunc returns the time at which a job should next start, given the
// time its previous run started.
type NextFunc func(lastStart time.Time) time.Time

// Daily returns a NextFunc that schedules a job at each of the given times
// of day.
func Daily(at []Clock) NextFunc {
	return func(lastStart time.Time) time.Time { return NextAt(lastStart, at) }
}

// Every returns a NextFunc that schedules a job d after its previous start.
// If a run lasts longer than d, the next run starts as soon as it ends.
func Every(d time.Duration) NextFunc {
	return func(lastStart time.Time) time.Time { return lastStart.Add(d) }
}

// Run calls job each time next says, until ctx is canceled. If runOnStart
// is true, job is also called once immediately. Calls are sequential, so
// two runs of the same job never overlap. The name is used only in logs.
//
// Run blocks until ctx is canceled. It does not wait for a canceled job to
// return early; job is expected to honour ctx itself.
func Run(ctx context.Context, name string, next NextFunc, runOnStart bool, job func(context.Context)) {
	lastStart := time.Now()
	if runOnStart {
		job(ctx)
	}
	for {
		at := next(lastStart)
		logNext(ctx, name, at)
		if !sleepUntil(ctx, at) {
			return
		}
		lastStart = time.Now()
		job(ctx)
	}
}

// logNext records when a job will next run. Waits shorter than an hour are
// logged at debug level so that frequent jobs do not flood the log.
func logNext(ctx context.Context, name string, at time.Time) {
	wait := time.Until(at)
	level := slog.LevelDebug
	if wait >= time.Hour {
		level = slog.LevelInfo
	}
	slog.Log(ctx, level, "Next run scheduled",
		"job", name, "at", at.Format(time.RFC3339), "in", wait.Round(time.Second).String())
}

// sleepUntil blocks until the wall clock reaches t or ctx is canceled. It
// reports whether t was reached.
func sleepUntil(ctx context.Context, t time.Time) bool {
	for {
		wait := time.Until(t)
		if wait <= 0 {
			return ctx.Err() == nil
		}
		timer := time.NewTimer(min(wait, maxSleep))
		select {
		case <-ctx.Done():
			timer.Stop()
			return false
		case <-timer.C:
		}
	}
}
