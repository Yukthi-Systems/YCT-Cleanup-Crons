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

package jobs

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// statementTimeout bounds the run time of every single batch statement.
const statementTimeout = 2 * time.Minute

// Batch controls how many rows a job changes per statement and how long
// it waits between statements.
type Batch struct {
	// Size is the maximum number of rows changed per statement.
	Size int
	// Pause is a short sleep between batches to spread out the load (WAL,
	// replication, autovacuum). Zero disables it.
	Pause time.Duration
}

// DB is the subset of a pgx connection that job steps use. It is
// satisfied by *pgxpool.Conn and *pgxpool.Pool.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Begin(ctx context.Context) (pgx.Tx, error)
}

// step is one batched statement of a job.
type step struct {
	// key names the count in Result and in the logs, e.g. "messages_deleted".
	key string
	// batch changes at most one batch of rows and returns how many.
	batch func(ctx context.Context, db DB) (int64, error)
}

// A Job is a named list of steps that run in order under one advisory
// lock. Jobs are created by [Retention], [SessionCleanup] and
// [StatusUpdate]; the zero value is not usable.
type Job struct {
	// Name identifies the job in logs, e.g. "retention".
	Name string

	lockKey int64         // pg_try_advisory_lock key, unique per job
	pause   time.Duration // sleep between batches
	steps   []step        // run in order
}

// Keys returns the keys under which the job reports its row counts in
// [Result].Counts, in the order the steps run.
func (j Job) Keys() []string {
	keys := make([]string, len(j.steps))
	for i, s := range j.steps {
		keys[i] = s.key
	}
	return keys
}

// A Result reports what one run of a job did.
type Result struct {
	// Skipped is true when another instance held this job's lock.
	Skipped bool
	// Counts maps step key to rows changed in this run.
	Counts map[string]int64
	// Errors maps step key (or "lock") to the error that stopped it.
	Errors map[string]error
}

// Failed reports whether any step failed.
func (r Result) Failed() bool { return len(r.Errors) > 0 }

// Run runs the job once, using one connection from pool.
//
// If another process holds the job's advisory lock, Run changes nothing
// and returns a Result with Skipped set. Otherwise it runs every step in
// order. A step that fails is recorded in Result.Errors and logged with
// "alert": true, and the remaining steps still run, unless ctx was
// canceled, in which case Run returns at once.
func (j Job) Run(ctx context.Context, pool *pgxpool.Pool) Result {
	res := Result{Counts: map[string]int64{}, Errors: map[string]error{}}

	// One dedicated connection per run: it holds the session-level
	// advisory lock and runs every statement of the job.
	conn, err := pool.Acquire(ctx)
	if err != nil {
		res.Errors["lock"] = err
		return res
	}
	defer conn.Release()

	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, j.lockKey).Scan(&locked); err != nil {
		res.Errors["lock"] = err
		return res
	}
	if !locked {
		res.Skipped = true
		return res
	}
	defer func() {
		// Use a fresh context: ctx may already be canceled on shutdown.
		uctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := conn.Exec(uctx, `SELECT pg_advisory_unlock($1)`, j.lockKey); err != nil {
			// Closing the connection releases the lock anyway.
			slog.Warn("Failed to release advisory lock; closing connection", "job", j.Name, "error", err)
			conn.Conn().Close(uctx)
		}
	}()

	for _, s := range j.steps {
		start := time.Now()
		n, err := inBatches(ctx, func(ctx context.Context) (int64, error) { return s.batch(ctx, conn) }, j.pause)
		res.Counts[s.key] = n
		if err != nil {
			res.Errors[s.key] = err
			slog.Error("Job step failed", "job", j.Name, "step", s.key, "rows", n, "error", err, "alert", true)
			if ctx.Err() != nil {
				return res // shutting down: do not start the next step
			}
			continue
		}
		slog.Debug("Job step finished", "job", j.Name, "step", s.key, "rows", n, "duration", time.Since(start).Round(time.Millisecond).String())
	}
	return res
}

// inBatches calls batch repeatedly until it reports zero rows, returns an
// error, or ctx is canceled, sleeping for pause between calls. It returns
// the total number of rows reported, including those from calls made
// before an error.
func inBatches(ctx context.Context, batch func(context.Context) (int64, error), pause time.Duration) (int64, error) {
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		n, err := batch(ctx)
		total += n
		if err != nil {
			return total, err
		}
		if n == 0 {
			return total, nil
		}
		if pause > 0 {
			t := time.NewTimer(pause)
			select {
			case <-ctx.Done():
				t.Stop()
				return total, ctx.Err()
			case <-t.C:
			}
		}
	}
}

// execer is the part of DB and pgx.Tx used by execCount.
type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// execCount executes sql with args on db, bounded by statementTimeout, and
// returns the number of rows it affected.
func execCount(ctx context.Context, db execer, sql string, args ...any) (int64, error) {
	qctx, cancel := context.WithTimeout(ctx, statementTimeout)
	defer cancel()
	tag, err := db.Exec(qctx, sql, args...)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
