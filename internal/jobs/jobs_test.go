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
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// These tests need no database. The behavior against real PostgreSQL is
// covered in integration_test.go.

// TestInBatchesLoopsUntilZero checks that inBatches stops at the first
// empty batch and sums the counts.
func TestInBatchesLoopsUntilZero(t *testing.T) {
	batches := []int64{5000, 5000, 1234, 0, 99} // 99 must never be reached
	calls := 0
	total, err := inBatches(context.Background(), func(context.Context) (int64, error) {
		n := batches[calls]
		calls++
		return n, nil
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 11234 || calls != 4 {
		t.Fatalf("total=%d calls=%d; want 11234 and 4", total, calls)
	}
}

// TestInBatchesStopsOnError checks that inBatches stops at the first error
// and still reports the rows changed before it.
func TestInBatchesStopsOnError(t *testing.T) {
	boom := errors.New("boom")
	calls := 0
	total, err := inBatches(context.Background(), func(context.Context) (int64, error) {
		calls++
		if calls == 3 {
			return 0, boom
		}
		return 10, nil
	}, 0)
	if !errors.Is(err, boom) || total != 20 || calls != 3 {
		t.Fatalf("total=%d calls=%d err=%v; want 20, 3, boom", total, calls, err)
	}
}

// TestInBatchesStopsOnCancel checks that canceling ctx interrupts the
// pause between batches.
func TestInBatchesStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	total, err := inBatches(ctx, func(context.Context) (int64, error) {
		calls++
		cancel()
		return 10, nil
	}, time.Hour) // the pause must be interrupted by the cancel
	if !errors.Is(err, context.Canceled) || total != 10 || calls != 1 {
		t.Fatalf("total=%d calls=%d err=%v", total, calls, err)
	}
}

// writeToFiles matches any statement that would remove or change rows in
// conversation_files.
var writeToFiles = regexp.MustCompile(`(?is)\b(DELETE\s+FROM|TRUNCATE(\s+TABLE)?|UPDATE|DROP\s+TABLE)\s+(ONLY\s+)?("?\w+"?\.)?"?conversation_files\b`)

// TestNoStatementTargetsConversationFiles scans every non-test Go file of
// this package, so a file-deleting statement cannot be added to any job.
func TestNoStatementTargetsConversationFiles(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	scanned := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		scanned++
		if m := writeToFiles.Find(src); m != nil {
			t.Errorf("%s contains %q: conversation_files records must never be deleted or modified", f, m)
		}
	}
	if scanned < 4 {
		t.Fatalf("scanned %d source files; expected all job files", scanned)
	}
	for _, bad := range []string{"DELETE FROM conversation_files", "delete from public.conversation_files", "TRUNCATE conversation_files"} {
		if !writeToFiles.MatchString(bad) {
			t.Errorf("pattern misses %q", bad)
		}
	}
}

// Deleting a conversation cascades to conversation_files, so both
// conversation statements must exclude conversations that own files.
func TestConversationStatementsExcludeConversationsWithFiles(t *testing.T) {
	guard := regexp.MustCompile(`NOT EXISTS \(SELECT 1 FROM conversation_files f WHERE f\.conversation_id = c\.conversation_id\)`)
	for name, sql := range map[string]string{
		"lockEmptyConversationsSQL":   lockEmptyConversationsSQL,
		"deleteEmptyConversationsSQL": deleteEmptyConversationsSQL,
	} {
		if !guard.MatchString(sql) {
			t.Errorf("%s does not exclude conversations that have files", name)
		}
		for _, want := range []string{"FROM messages m", "FROM conversation_members cm", "make_interval(days =>"} {
			if !strings.Contains(sql, want) {
				t.Errorf("%s is missing %q", name, want)
			}
		}
	}
	if !strings.Contains(lockEmptyConversationsSQL, "FOR UPDATE SKIP LOCKED") {
		t.Error("candidate conversations must be locked before they are deleted")
	}
}

// TestStatementsAreBatched checks that every selecting statement is
// limited by a batch-size parameter.
func TestStatementsAreBatched(t *testing.T) {
	for name, sql := range map[string]string{
		"deleteMessagesSQL":         deleteMessagesSQL,
		"deleteSessionsSQL":         deleteSessionsSQL,
		"lockEmptyConversationsSQL": lockEmptyConversationsSQL,
		"updateStatusSQL":           updateStatusSQL,
	} {
		if !regexp.MustCompile(`LIMIT \$\d`).MatchString(sql) {
			t.Errorf("%s has no LIMIT parameter", name)
		}
	}
}

// The status update must skip DND and unchanged rows both when picking the
// batch and on the row actually updated (the latter is what PostgreSQL
// re-checks after a concurrent change).
func TestStatusUpdateGuards(t *testing.T) {
	if n := strings.Count(updateStatusSQL, "account_status <> 'DND'"); n != 2 {
		t.Errorf("DND guard appears %d times; want 2 (subquery and outer UPDATE)", n)
	}
	if n := strings.Count(updateStatusSQL, "account_status <> (CASE"); n != 2 {
		t.Errorf("changed-rows guard appears %d times; want 2", n)
	}
	if strings.Count(updateStatusSQL, "UPDATE users") != 1 || !strings.Contains(updateStatusSQL, "WHERE identity_id IN (") {
		t.Error("status update must be restricted to a batch of identity_ids")
	}
}

// TestJobsHaveDistinctLocks checks that no two jobs share an advisory lock
// key and that sessions are no longer part of the retention job.
func TestJobsHaveDistinctLocks(t *testing.T) {
	seen := map[int64]string{}
	for _, j := range []Job{Retention(RetentionConfig{}), SessionCleanup(Batch{}), StatusUpdate(StatusConfig{})} {
		if other, dup := seen[j.lockKey]; dup {
			t.Errorf("%s and %s share lock key %#x", j.Name, other, j.lockKey)
		}
		seen[j.lockKey] = j.Name
	}
	// Sessions are no longer part of the daily retention job.
	for _, k := range Retention(RetentionConfig{}).Keys() {
		if strings.HasPrefix(k, "sessions") {
			t.Errorf("retention job still has step %q", k)
		}
	}
}
