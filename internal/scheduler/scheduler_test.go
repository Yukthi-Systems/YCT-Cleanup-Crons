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

package scheduler

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// TestNextAt checks the next start time around the 04:00 slot, across a
// month boundary, with several slots, and in a non-UTC time zone.
func TestNextAt(t *testing.T) {
	ist, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		t.Fatal(err)
	}
	d := func(day, h, m int) time.Time { return time.Date(2026, 12, day, h, m, 0, 0, ist) }
	at4 := []Clock{{4, 0}}

	tests := []struct {
		name string
		now  time.Time
		at   []Clock
		want time.Time
	}{
		{"before 4 AM -> today", d(8, 1, 0), at4, d(8, 4, 0)},
		{"after 4 AM -> tomorrow", d(8, 9, 0), at4, d(9, 4, 0)},
		{"exactly 4 AM -> tomorrow (no double run)", d(8, 4, 0), at4, d(9, 4, 0)},
		{"month rollover", d(31, 5, 0), at4, time.Date(2027, 1, 1, 4, 0, 0, 0, ist)},
		{"two slots", d(8, 5, 0), []Clock{{4, 0}, {16, 30}}, d(8, 16, 30)},
	}
	for _, tc := range tests {
		if got := NextAt(tc.now, tc.at); !got.Equal(tc.want) {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}

// TestParseClocks checks sorting, de-duplication and rejection of invalid
// times.
func TestParseClocks(t *testing.T) {
	got, err := ParseClocks("16:30, 04:00,04:00")
	if err != nil || len(got) != 2 || got[0] != (Clock{4, 0}) || got[1] != (Clock{16, 30}) {
		t.Fatalf("got %v %v", got, err)
	}
	for _, bad := range []string{"", "4", "24:00", "04:60", "4am"} {
		if _, err := ParseClocks(bad); err == nil {
			t.Errorf("ParseClocks(%q) should fail", bad)
		}
	}
}

// TestDailyAndEvery checks the two NextFunc constructors.
func TestDailyAndEvery(t *testing.T) {
	start := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	if got := Every(5 * time.Minute)(start); !got.Equal(start.Add(5 * time.Minute)) {
		t.Errorf("Every(5m) = %v", got)
	}
	if got := Daily([]Clock{{4, 0}})(start); !got.Equal(time.Date(2026, 12, 9, 4, 0, 0, 0, time.UTC)) {
		t.Errorf("Daily(04:00) = %v", got)
	}
}

// TestRunOnStartAndStop checks that runOnStart runs the job immediately and
// that Run returns once ctx is canceled.
func TestRunOnStartAndStop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var runs atomic.Int32
	done := make(chan struct{})
	go func() {
		Run(ctx, "test", Daily([]Clock{{4, 0}}), true, func(context.Context) {
			runs.Add(1)
			cancel()
		})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
	if n := runs.Load(); n != 1 {
		t.Fatalf("runs = %d; want 1", n)
	}
}

// TestRunIntervalNeverOverlaps checks that a job slower than its interval
// runs back to back, never concurrently.
func TestRunIntervalNeverOverlaps(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var running, runs atomic.Int32
	done := make(chan struct{})
	go func() {
		Run(ctx, "test", Every(time.Millisecond), true, func(context.Context) {
			if !running.CompareAndSwap(0, 1) {
				t.Error("runs overlapped")
			}
			time.Sleep(5 * time.Millisecond)
			running.Store(0)
			if runs.Add(1) == 3 {
				cancel()
			}
		})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
	if n := runs.Load(); n != 3 {
		t.Fatalf("runs = %d; want 3", n)
	}
}
