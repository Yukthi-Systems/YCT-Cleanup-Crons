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

import "context"

// sessionLockKey is ASCII "YCTSESSN" as an int64.
const sessionLockKey int64 = 0x594354534553534E

// deleteSessionsSQL deletes at most $1 expired sessions.
const deleteSessionsSQL = `
DELETE FROM sessions
WHERE refresh_token IN (
    SELECT refresh_token FROM sessions
    WHERE expires_at < NOW()
    LIMIT $1
)`

// SessionCleanup returns a job that deletes every session whose expires_at
// is in the past, b.Size rows at a time. It reports its count under
// "sessions_deleted".
func SessionCleanup(b Batch) Job {
	return Job{
		Name:    "session-cleanup",
		lockKey: sessionLockKey,
		pause:   b.Pause,
		steps: []step{
			{"sessions_deleted", func(ctx context.Context, db DB) (int64, error) {
				return execCount(ctx, db, deleteSessionsSQL, b.Size)
			}},
		},
	}
}
