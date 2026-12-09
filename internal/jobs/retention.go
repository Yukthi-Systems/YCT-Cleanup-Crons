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

	"github.com/jackc/pgx/v5"
)

// retentionLockKey is ASCII "YCTCLEAN" as an int64.
const retentionLockKey int64 = 0x594354434C45414E

// RetentionConfig configures the daily retention job.
type RetentionConfig struct {
	// MessageRetentionDays: messages older than this are deleted.
	MessageRetentionDays int
	// ConversationRetentionDays: empty conversations older than this are
	// deleted.
	ConversationRetentionDays int
	Batch                     Batch
}

// SQL for the retention job. PostgreSQL has no DELETE ... LIMIT, so the
// batch limit is applied in a primary-key subquery.
const (
	deleteMessagesSQL = `
DELETE FROM messages
WHERE message_id IN (
    SELECT message_id FROM messages
    WHERE created_at < NOW() - make_interval(days => $1)
    LIMIT $2
)`

	// lockEmptyConversationsSQL picks one batch of candidates and locks
	// them. SKIP LOCKED leaves rows that the application is using alone.
	lockEmptyConversationsSQL = `
SELECT c.conversation_id FROM conversations c
WHERE c.created_at < NOW() - make_interval(days => $1)
  AND NOT EXISTS (SELECT 1 FROM messages m WHERE m.conversation_id = c.conversation_id)
  AND NOT EXISTS (SELECT 1 FROM conversation_members cm WHERE cm.conversation_id = c.conversation_id)
  AND NOT EXISTS (SELECT 1 FROM conversation_files f WHERE f.conversation_id = c.conversation_id)
LIMIT $2
FOR UPDATE SKIP LOCKED`

	// deleteEmptyConversationsSQL re-checks every condition with a fresh
	// snapshot after the rows are locked (see deleteConversationsBatch).
	deleteEmptyConversationsSQL = `
DELETE FROM conversations c
WHERE c.conversation_id = ANY($1::uuid[])
  AND c.created_at < NOW() - make_interval(days => $2)
  AND NOT EXISTS (SELECT 1 FROM messages m WHERE m.conversation_id = c.conversation_id)
  AND NOT EXISTS (SELECT 1 FROM conversation_members cm WHERE cm.conversation_id = c.conversation_id)
  AND NOT EXISTS (SELECT 1 FROM conversation_files f WHERE f.conversation_id = c.conversation_id)`
)

// Retention returns a job that deletes stale chat data. It reports its
// counts under "messages_deleted" and "conversations_deleted". Its steps
// run in order:
//
//  1. messages older than MessageRetentionDays. Replies go with their
//     parent through parent_message_id ON DELETE CASCADE and are not part
//     of the count (PostgreSQL does not report cascaded rows);
//  2. conversations older than ConversationRetentionDays with no
//     messages, no members and no files left.
func Retention(cfg RetentionConfig) Job {
	return Job{
		Name:    "retention",
		lockKey: retentionLockKey,
		pause:   cfg.Batch.Pause,
		steps: []step{
			{"messages_deleted", func(ctx context.Context, db DB) (int64, error) {
				return execCount(ctx, db, deleteMessagesSQL, cfg.MessageRetentionDays, cfg.Batch.Size)
			}},
			{"conversations_deleted", func(ctx context.Context, db DB) (int64, error) {
				return deleteConversationsBatch(ctx, db, cfg.ConversationRetentionDays, cfg.Batch.Size)
			}},
		},
	}
}

// deleteConversationsBatch deletes at most batchSize conversations older
// than retentionDays that have no messages, members or files, and returns
// how many it deleted.
//
// Deleting a conversation cascades to conversation_files, so the "has no
// files" check must hold at the moment of the delete. A single DELETE ...
// WHERE NOT EXISTS is not enough under READ COMMITTED: a file inserted and
// committed while the DELETE waits for a row lock would be invisible to the
// statement's snapshot and then removed by the cascade.
//
// So, in one transaction:
//  1. lock the candidate rows FOR UPDATE. From then on, any new insert into
//     conversation_files, messages or conversation_members for these
//     conversations blocks on its foreign-key check (FOR KEY SHARE);
//  2. DELETE with every condition re-checked. This is a new statement, so it
//     takes a new snapshot that sees everything committed before step 1.
//
// A blocked insert then fails its foreign-key check and is rejected; a file
// row is never removed.
func deleteConversationsBatch(ctx context.Context, db DB, retentionDays, batchSize int) (n int64, err error) {
	qctx, cancel := context.WithTimeout(ctx, statementTimeout)
	defer cancel()

	tx, err := db.Begin(qctx)
	if err != nil {
		return 0, err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback(context.Background())
		}
	}()

	rows, err := tx.Query(qctx, lockEmptyConversationsSQL, retentionDays, batchSize)
	if err != nil {
		return 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[[16]byte])
	if err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, tx.Commit(qctx)
	}

	n, err = execCount(qctx, tx, deleteEmptyConversationsSQL, ids, retentionDays)
	if err != nil {
		return 0, err
	}
	if err = tx.Commit(qctx); err != nil {
		return 0, err
	}
	// n == 0 means every locked candidate gained a message, member or file
	// before the re-check; returning 0 ends the loop instead of spinning.
	return n, nil
}
