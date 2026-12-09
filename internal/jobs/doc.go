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

// Package jobs implements the scheduled database jobs for the Yukthi Chat
// PostgreSQL database.
//
// There are three jobs, each built by its own constructor:
//
//   - [Retention] deletes old messages and old, empty conversations.
//   - [SessionCleanup] deletes expired sessions.
//   - [StatusUpdate] derives users.account_status (ONLINE, AWAY, OFFLINE)
//     from last_seen_at, never changing DND.
//
// A [Job] is a list of steps. [Job.Run] runs them in order on a single
// connection while holding a PostgreSQL advisory lock unique to the job,
// so two replicas never run the same job at once. Every step changes rows
// in batches of at most [Batch].Size rows; each batch commits on its own,
// so no transaction stays open for long.
//
// # File records
//
// No job ever deletes a conversation_files row. No statement in this
// package targets that table, and because conversation_files references
// conversations with ON DELETE CASCADE, the retention job skips any
// conversation that still owns a file. The tests enforce both rules.
package jobs
