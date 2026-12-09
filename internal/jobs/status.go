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
	"time"
)

// statusLockKey is ASCII "YCTSTATS" as an int64.
const statusLockKey int64 = 0x5943545354415453

// StatusConfig configures the presence status job.
type StatusConfig struct {
	// OnlineWindow: seen within this long ago -> ONLINE.
	OnlineWindow time.Duration
	// AwayWindow: seen within this long ago (but not OnlineWindow) -> AWAY;
	// otherwise OFFLINE.
	AwayWindow time.Duration
	Batch      Batch
}

// derivedStatusSQL is the status a user should have, from last_seen_at.
// $1 and $2 are the online and away windows in seconds.
const derivedStatusSQL = `(CASE
        WHEN last_seen_at >= NOW() - make_interval(secs => $1) THEN 'ONLINE'
        WHEN last_seen_at >= NOW() - make_interval(secs => $2) THEN 'AWAY'
        ELSE 'OFFLINE'
    END)`

// updateStatusSQL updates one batch of users whose stored status differs
// from the derived one.
//
//   - Only rows that actually change are written, so a run where nobody's
//     status moved writes nothing (no table bloat, no WAL, no churn).
//   - DND is set by the user and is never overwritten.
//   - updated_at is touched only on rows whose status changed.
//
// The conditions are repeated on the outer UPDATE on purpose: under READ
// COMMITTED PostgreSQL re-evaluates them against the latest row version if
// the row changed concurrently, so a user who switches to DND, or comes
// online, while the batch runs is not overwritten with a stale value.
const updateStatusSQL = `
UPDATE users
SET account_status = ` + derivedStatusSQL + `,
    updated_at = NOW()
WHERE identity_id IN (
    SELECT identity_id FROM users
    WHERE account_status <> 'DND'
      AND account_status <> ` + derivedStatusSQL + `
    LIMIT $3
)
  AND account_status <> 'DND'
  AND account_status <> ` + derivedStatusSQL

// StatusUpdate returns a job that sets users.account_status from
// last_seen_at: ONLINE if the user was seen within cfg.OnlineWindow, AWAY
// if within cfg.AwayWindow, OFFLINE otherwise. Users in DND are never
// changed, and only users whose status actually changes are written. It
// reports its count under "users_status_updated".
func StatusUpdate(cfg StatusConfig) Job {
	online, away := cfg.OnlineWindow.Seconds(), cfg.AwayWindow.Seconds()
	return Job{
		Name:    "status-update",
		lockKey: statusLockKey,
		pause:   cfg.Batch.Pause,
		steps: []step{
			{"users_status_updated", func(ctx context.Context, db DB) (int64, error) {
				return execCount(ctx, db, updateStatusSQL, online, away, cfg.Batch.Size)
			}},
		},
	}
}
