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

// Integration tests against a real PostgreSQL. They run only when
// TEST_DATABASE_URL is set, for example:
//
//	TEST_DATABASE_URL=postgres://postgres@localhost:5432/postgres?sslmode=disable go test ./...
//
// Each test creates its own schema from testdata/schema.sql and drops it
// afterwards, so any scratch database works. Row ages are set with
// NOW() - interval inside PostgreSQL, so clock skew between the test host
// and the server does not matter.

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const retentionDays = 90

var schemaSeq atomic.Int64

// testDB returns a pool whose search_path is a fresh schema containing the
// chat tables, plus a seeded user.
func testDB(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping PostgreSQL integration test")
	}
	ctx := context.Background()
	schema := fmt.Sprintf("yct_crons_test_%d_%d", os.Getpid(), schemaSeq.Add(1))

	admin, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		admin.Close(context.Background())
	})

	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	ddl, err := os.ReadFile("testdata/schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(ddl)); err != nil {
		t.Fatalf("apply schema: %v", err)
	}
	return pool, user(t, pool, "OFFLINE", "0 seconds")
}

// batch returns a Batch of the given size with no pause.
func batch(size int) Batch { return Batch{Size: size} }

// retention returns the retention job with 90-day retention periods.
func retention(size int) Job {
	return Retention(RetentionConfig{MessageRetentionDays: retentionDays, ConversationRetentionDays: retentionDays, Batch: batch(size)})
}

// status returns the status update job with 5m online and 1h away windows.
func status(size int) Job {
	return StatusUpdate(StatusConfig{OnlineWindow: 5 * time.Minute, AwayWindow: time.Hour, Batch: batch(size)})
}

// one runs an INSERT ... RETURNING and returns the id. Ages passed to
// the helpers below are PostgreSQL interval literals, e.g. "90 days 1 hour".
func one(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) string {
	t.Helper()
	var id string
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		t.Fatalf("%v\n%s", err, sql)
	}
	return id
}

// user inserts a user with the given status, last seen lastSeenAgo ago,
// and returns its identity_id.
func user(t *testing.T, pool *pgxpool.Pool, status, lastSeenAgo string) string {
	return one(t, pool, `
INSERT INTO users (identity_id, email, domain, organization_id, organization_name,
                   enable_file_sharing, file_size_limit_mb, enable_group_chat, enable_direct_chat,
                   account_status, last_seen_at, updated_at)
VALUES (gen_random_uuid(), gen_random_uuid()::text || '@example.com', 'example.com', gen_random_uuid(), 'Org',
        true, 10, true, true, $1, NOW() - $2::interval, NOW() - interval '30 days')
RETURNING identity_id::text`, status, lastSeenAgo)
}

// conversation inserts a conversation created age ago and returns its id.
func conversation(t *testing.T, pool *pgxpool.Pool, age string) string {
	return one(t, pool, `
INSERT INTO conversations (conversation_id, organization_id, conversation_type, created_at)
VALUES (gen_random_uuid(), gen_random_uuid(), 'GROUP', NOW() - $1::interval)
RETURNING conversation_id::text`, age)
}

// message inserts a message created age ago, optionally as a reply to
// parent, and returns its id.
func message(t *testing.T, pool *pgxpool.Pool, conv, sender, age string, parent *string) string {
	return one(t, pool, `
INSERT INTO messages (message_id, organization_id, conversation_id, sender_id, parent_message_id, content, created_at)
VALUES (gen_random_uuid(), gen_random_uuid(), $1, $2, $3, 'hi', NOW() - $4::interval)
RETURNING message_id::text`, conv, sender, parent, age)
}

// member adds user to conv.
func member(t *testing.T, pool *pgxpool.Pool, conv, user string) {
	one(t, pool, `
INSERT INTO conversation_members (conversation_id, identity_id) VALUES ($1, $2)
RETURNING conversation_id::text`, conv, user)
}

// file inserts a file record in conv created age ago and returns its id.
func file(t *testing.T, pool *pgxpool.Pool, conv, uploader, age string) string {
	return one(t, pool, `
INSERT INTO conversation_files (file_id, organization_id, conversation_id, uploader_id,
                                file_name, file_type, file_size_bytes, created_at)
VALUES (gen_random_uuid(), gen_random_uuid(), $1, $2, 'a.pdf', 'application/pdf', 1024, NOW() - $3::interval)
RETURNING file_id::text`, conv, uploader, age)
}

// session inserts a session for user that expires expiresIn from now
// (negative for already expired) and returns its refresh token.
func session(t *testing.T, pool *pgxpool.Pool, user, expiresIn string) string {
	return one(t, pool, `
INSERT INTO sessions (identity_id, organization_id, refresh_token, sso_token, expires_at)
VALUES ($1, gen_random_uuid(), gen_random_uuid(), 'sso', NOW() + $2::interval)
RETURNING refresh_token::text`, user, expiresIn)
}

// exists reports whether table has a row whose column col equals id.
func exists(t *testing.T, pool *pgxpool.Pool, table, col, id string) bool {
	t.Helper()
	var ok bool
	q := fmt.Sprintf("SELECT EXISTS (SELECT 1 FROM %s WHERE %s = $1)", table, col)
	if err := pool.QueryRow(context.Background(), q, id).Scan(&ok); err != nil {
		t.Fatal(err)
	}
	return ok
}

// count returns the number of rows in table.
func count(t *testing.T, pool *pgxpool.Pool, table string) int64 {
	t.Helper()
	var n int64
	if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM "+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// mustRun runs job and fails the test if it was skipped or any step failed.
func mustRun(t *testing.T, pool *pgxpool.Pool, job Job) Result {
	t.Helper()
	res := job.Run(context.Background(), pool)
	if res.Skipped || res.Failed() {
		t.Fatalf("%s: skipped=%v errors=%v", job.Name, res.Skipped, res.Errors)
	}
	return res
}

// ---- retention job ----

// Rows one hour on either side of the retention cutoff: only the older
// ones are deleted.
func TestRetentionBoundary(t *testing.T) {
	pool, u := testDB(t)

	active := conversation(t, pool, "1 day")
	member(t, pool, active, u) // keeps the conversation itself out of step 2
	justInside := message(t, pool, active, u, "89 days 23 hours", nil)
	justOutside := message(t, pool, active, u, "90 days 1 hour", nil)

	convInside := conversation(t, pool, "89 days 23 hours")
	convOutside := conversation(t, pool, "90 days 1 hour")

	res := mustRun(t, pool, retention(5000))

	if !exists(t, pool, "messages", "message_id", justInside) {
		t.Error("message just inside retention was deleted")
	}
	if exists(t, pool, "messages", "message_id", justOutside) {
		t.Error("message just outside retention was kept")
	}
	if !exists(t, pool, "conversations", "conversation_id", convInside) {
		t.Error("empty conversation just inside retention was deleted")
	}
	if exists(t, pool, "conversations", "conversation_id", convOutside) {
		t.Error("empty conversation just outside retention was kept")
	}
	if res.Counts["messages_deleted"] != 1 || res.Counts["conversations_deleted"] != 1 {
		t.Errorf("counts = %v; want 1 message and 1 conversation", res.Counts)
	}
}

// The job relies on parent_message_id ON DELETE CASCADE to remove replies:
// an old parent takes its recent replies with it, an old reply under a
// recent parent is deleted on its own, and the cascaded rows are not part
// of the reported count.
func TestReplyCascade(t *testing.T) {
	pool, u := testDB(t)
	conv := conversation(t, pool, "1 day")
	member(t, pool, conv, u)

	oldParent := message(t, pool, conv, u, "200 days", nil)
	recentReply := message(t, pool, conv, u, "1 day", &oldParent)
	one(t, pool, `
INSERT INTO channel_threads (thread_root_message_id, conversation_id, organization_id, identity_id)
VALUES ($1, $2, gen_random_uuid(), $3) RETURNING identity_id::text`, oldParent, conv, u)

	recentParent := message(t, pool, conv, u, "1 day", nil)
	oldReply := message(t, pool, conv, u, "200 days", &recentParent)

	res := mustRun(t, pool, retention(5000))

	if exists(t, pool, "messages", "message_id", oldParent) || exists(t, pool, "messages", "message_id", recentReply) {
		t.Error("old parent and its recent reply should both be gone (cascade)")
	}
	if exists(t, pool, "messages", "message_id", oldReply) {
		t.Error("old reply should be deleted")
	}
	if !exists(t, pool, "messages", "message_id", recentParent) {
		t.Error("recent parent must be kept even though its old reply was deleted")
	}
	if n := count(t, pool, "channel_threads"); n != 0 {
		t.Errorf("channel_threads rows left: %d; want 0 (cascade from thread root)", n)
	}
	// 3 rows are gone, but only the 2 matched directly are reported.
	if res.Counts["messages_deleted"] != 2 {
		t.Errorf("messages_deleted = %d; want 2 (cascaded reply not counted)", res.Counts["messages_deleted"])
	}
}

// TestEmptyConversationPredicate checks which old conversations count as
// empty: no messages, no members and no files.
func TestEmptyConversationPredicate(t *testing.T) {
	pool, u := testDB(t)
	const old, recent = "200 days", "1 day"

	type tc struct {
		name     string
		id       string
		wantKept bool
	}
	var cases []tc
	add := func(name string, wantKept bool, setup func(conv string), age string) {
		conv := conversation(t, pool, age)
		if setup != nil {
			setup(conv)
		}
		cases = append(cases, tc{name, conv, wantKept})
	}

	add("old, no messages/members/files", false, nil, old)
	add("old, only old messages (emptied by step 1 first)", false, func(c string) {
		message(t, pool, c, u, old, nil)
		message(t, pool, c, u, old, nil)
	}, old)
	add("old, has a member", true, func(c string) { member(t, pool, c, u) }, old)
	add("old, has a recent message", true, func(c string) { message(t, pool, c, u, recent, nil) }, old)
	add("old, has an old file only", true, func(c string) { file(t, pool, c, u, old) }, old)
	add("recent, empty", true, nil, recent)

	mustRun(t, pool, retention(5000))

	for _, c := range cases {
		if got := exists(t, pool, "conversations", "conversation_id", c.id); got != c.wantKept {
			t.Errorf("%s: kept=%v; want %v", c.name, got, c.wantKept)
		}
	}
}

// File records are never deleted by any job: not directly, not through the
// conversation cascade, and regardless of their age.
func TestFilesNeverDeleted(t *testing.T) {
	pool, u := testDB(t)

	var fileIDs, fileConvs []string
	for i := 0; i < 3; i++ {
		// An old conversation whose messages all expire and which has no
		// members: without the guard, the retention job would delete it
		// and cascade to its files.
		conv := conversation(t, pool, "1000 days")
		message(t, pool, conv, u, "1000 days", nil)
		fileIDs = append(fileIDs, file(t, pool, conv, u, "1000 days"), file(t, pool, conv, u, "500 days"))
		fileConvs = append(fileConvs, conv)
	}
	busy := conversation(t, pool, "1000 days")
	member(t, pool, busy, u)
	fileIDs = append(fileIDs, file(t, pool, busy, u, "1000 days"))
	session(t, pool, u, "-1 day")

	before := count(t, pool, "conversation_files")
	// Every job, small batches, several runs.
	for i := 0; i < 3; i++ {
		for _, j := range []Job{retention(1), SessionCleanup(batch(1)), status(1)} {
			mustRun(t, pool, j)
		}
	}

	if after := count(t, pool, "conversation_files"); after != before {
		t.Fatalf("conversation_files: %d rows before, %d after", before, after)
	}
	for _, id := range fileIDs {
		if !exists(t, pool, "conversation_files", "file_id", id) {
			t.Errorf("file %s was deleted", id)
		}
	}
	for _, conv := range fileConvs {
		if !exists(t, pool, "conversations", "conversation_id", conv) {
			t.Errorf("conversation %s owning files was deleted", conv)
		}
	}
	if n := count(t, pool, "messages"); n != 0 {
		t.Errorf("old messages left: %d; want 0 (files must not block message cleanup)", n)
	}
}

// A file being uploaded (not yet committed) to an empty old conversation
// holds a key-share lock on it; the retention job must skip that
// conversation instead of deleting it and cascading to the file.
func TestConcurrentFileUploadIsNotCascaded(t *testing.T) {
	pool, u := testDB(t)
	ctx := context.Background()
	conv := conversation(t, pool, "200 days")

	upload, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var fileID string
	err = upload.QueryRow(ctx, `
INSERT INTO conversation_files (file_id, organization_id, conversation_id, uploader_id,
                                file_name, file_type, file_size_bytes)
VALUES (gen_random_uuid(), gen_random_uuid(), $1, $2, 'b.pdf', 'application/pdf', 1)
RETURNING file_id::text`, conv, u).Scan(&fileID)
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan Result, 1)
	go func() { done <- retention(5000).Run(ctx, pool) }()
	var res Result
	select {
	case res = <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("retention job blocked on the uploading transaction")
	}
	if err := upload.Commit(ctx); err != nil {
		t.Fatalf("upload commit failed: %v", err)
	}
	if res.Failed() {
		t.Fatalf("run failed: %v", res.Errors)
	}
	if !exists(t, pool, "conversation_files", "file_id", fileID) {
		t.Fatal("file uploaded during cleanup was deleted")
	}
	if !exists(t, pool, "conversations", "conversation_id", conv) {
		t.Fatal("conversation with an in-flight upload was deleted")
	}
}

// ---- session cleanup job ----

// TestSessionCleanup checks that only expired sessions are deleted, across
// several batches.
func TestSessionCleanup(t *testing.T) {
	pool, u := testDB(t)
	expired := session(t, pool, u, "-1 minute")
	valid := session(t, pool, u, "1 minute")
	for i := 0; i < 5; i++ {
		session(t, pool, u, "-10 days")
	}

	res := mustRun(t, pool, SessionCleanup(batch(2)))

	if exists(t, pool, "sessions", "refresh_token", expired) || !exists(t, pool, "sessions", "refresh_token", valid) {
		t.Error("want only expired sessions deleted")
	}
	if res.Counts["sessions_deleted"] != 6 {
		t.Errorf("sessions_deleted = %d; want 6", res.Counts["sessions_deleted"])
	}
}

// ---- status update job ----

// TestStatusUpdateTransitions checks the ONLINE / AWAY / OFFLINE thresholds
// and that DND is never changed.
func TestStatusUpdateTransitions(t *testing.T) {
	pool, _ := testDB(t)
	cases := []struct {
		name, from, seen, want string
	}{
		{"seen 1m ago -> ONLINE", "OFFLINE", "1 minute", "ONLINE"},
		{"seen 30m ago -> AWAY", "ONLINE", "30 minutes", "AWAY"},
		{"seen 2h ago -> OFFLINE", "ONLINE", "2 hours", "OFFLINE"},
		{"just inside online window", "AWAY", "4 minutes 50 seconds", "ONLINE"},
		{"just outside online window", "ONLINE", "5 minutes 10 seconds", "AWAY"},
		{"DND, seen long ago -> stays DND", "DND", "30 days", "DND"},
		{"DND, seen now -> stays DND", "DND", "0 seconds", "DND"},
	}
	ids := make([]string, len(cases))
	for i, c := range cases {
		ids[i] = user(t, pool, c.from, c.seen)
	}

	mustRun(t, pool, status(5000))

	for i, c := range cases {
		var got string
		if err := pool.QueryRow(context.Background(), `SELECT account_status FROM users WHERE identity_id = $1`, ids[i]).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != c.want {
			t.Errorf("%s: status %s; want %s", c.name, got, c.want)
		}
	}
}

// Rows whose status is already right are not written at all: their
// updated_at and row version (xmin) stay the same, and a second run
// changes nothing.
func TestStatusUpdateOnlyWritesChangedRows(t *testing.T) {
	pool, seeded := testDB(t) // seeded: OFFLINE, seen now -> must change to ONLINE
	ctx := context.Background()

	unchanged := []string{
		user(t, pool, "ONLINE", "1 minute"),
		user(t, pool, "AWAY", "30 minutes"),
		user(t, pool, "OFFLINE", "2 hours"),
		user(t, pool, "DND", "2 hours"),
	}
	snapshot := func(id string) (xmin string, updated time.Time) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT xmin::text, updated_at FROM users WHERE identity_id = $1`, id).Scan(&xmin, &updated); err != nil {
			t.Fatal(err)
		}
		return
	}
	type snap struct {
		xmin    string
		updated time.Time
	}
	before := map[string]snap{}
	for _, id := range append(unchanged, seeded) {
		x, u := snapshot(id)
		before[id] = snap{x, u}
	}

	res := mustRun(t, pool, status(5000))
	if res.Counts["users_status_updated"] != 1 {
		t.Errorf("users_status_updated = %d; want 1", res.Counts["users_status_updated"])
	}
	for _, id := range unchanged {
		x, u := snapshot(id)
		if x != before[id].xmin || !u.Equal(before[id].updated) {
			t.Errorf("user %s was rewritten although its status did not change", id)
		}
	}
	if _, u := snapshot(seeded); !u.After(before[seeded].updated) {
		t.Error("updated_at not refreshed on the user whose status changed")
	}

	if res := mustRun(t, pool, status(5000)); res.Counts["users_status_updated"] != 0 {
		t.Errorf("second run updated %d rows; want 0", res.Counts["users_status_updated"])
	}
}

// TestStatusUpdateBatches checks that every stale user is updated when the
// work spans several batches.
func TestStatusUpdateBatches(t *testing.T) {
	pool, _ := testDB(t)
	for i := 0; i < 7; i++ {
		user(t, pool, "ONLINE", "3 hours")
	}
	res := mustRun(t, pool, status(2))
	// 7 stale users plus the seeded user (OFFLINE, seen now -> ONLINE).
	if res.Counts["users_status_updated"] != 8 {
		t.Errorf("users_status_updated = %d; want 8", res.Counts["users_status_updated"])
	}
	var online int64
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM users WHERE account_status = 'ONLINE' AND last_seen_at < NOW() - interval '1 hour'`).Scan(&online); err != nil {
		t.Fatal(err)
	}
	if online != 0 {
		t.Errorf("%d stale users still ONLINE", online)
	}
}

// ---- locking ----

// TestSecondInstanceIsSkippedPerJob checks that a job is skipped while
// another instance holds its lock, and that other jobs are not blocked.
func TestSecondInstanceIsSkippedPerJob(t *testing.T) {
	pool, u := testDB(t)
	ctx := context.Background()
	session(t, pool, u, "-1 day")

	holder, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Release()
	if _, err := holder.Exec(ctx, `SELECT pg_advisory_lock($1)`, sessionLockKey); err != nil {
		t.Fatal(err)
	}

	if res := SessionCleanup(batch(10)).Run(ctx, pool); !res.Skipped {
		t.Fatal("session cleanup should be skipped while another instance holds its lock")
	}
	if n := count(t, pool, "sessions"); n != 1 {
		t.Errorf("skipped run deleted sessions")
	}
	// Other jobs have their own locks and still run.
	if res := status(10).Run(ctx, pool); res.Skipped || res.Failed() {
		t.Errorf("status job should not be blocked by the session lock: %+v", res)
	}
	if _, err := holder.Exec(ctx, `SELECT pg_advisory_unlock($1)`, sessionLockKey); err != nil {
		t.Fatal(err)
	}
}
