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

// Package config loads the service configuration from environment
// variables.
//
// Only DATABASE_URL is required; every other setting has a default. A value
// that is set but malformed is an error rather than being replaced by its
// default, so that a typo can never change how much data the jobs delete or
// how often they run.
package config

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Yukthi-Systems/YCT-Cleanup-Crons/internal/jobs"
	"github.com/Yukthi-Systems/YCT-Cleanup-Crons/internal/scheduler"
)

// Default values, used when the corresponding variable is unset or empty.
const (
	DefaultCleanupAt                 = "04:00"
	DefaultMessageRetentionDays      = 90
	DefaultConversationRetentionDays = 90
	DefaultSessionCleanupInterval    = time.Hour
	DefaultStatusUpdateInterval      = 5 * time.Minute
	DefaultStatusOnlineWindow        = 5 * time.Minute
	DefaultStatusAwayWindow          = time.Hour
	DefaultBatchSize                 = 5000
	DefaultBatchPause                = 100 * time.Millisecond
)

// MinInterval is the shortest accepted job interval. It protects the
// database from a typo such as "5s" instead of "5m".
const MinInterval = time.Minute

// Config is the complete service configuration.
type Config struct {
	// DatabaseURL is the PostgreSQL connection string.
	DatabaseURL string

	// CleanupAt lists the times of day at which the retention job runs.
	CleanupAt []scheduler.Clock
	// RunOnStart also runs the retention job once at startup.
	RunOnStart bool
	// Retention configures the retention job.
	Retention jobs.RetentionConfig

	// SessionCleanupInterval is how often expired sessions are deleted.
	// Zero disables the job.
	SessionCleanupInterval time.Duration

	// StatusUpdateInterval is how often users.account_status is refreshed.
	// Zero disables the job.
	StatusUpdateInterval time.Duration
	// Status configures the status update job.
	Status jobs.StatusConfig

	// Batch is the batching used by every job.
	Batch jobs.Batch
}

// Load reads the configuration using getenv, which is normally os.Getenv.
// It validates every variable and returns all problems found, joined into
// a single error.
func Load(getenv func(string) string) (Config, error) {
	var errs []error
	check := func(err error) {
		if err != nil {
			errs = append(errs, err)
		}
	}
	var err error

	cfg := Config{DatabaseURL: strings.TrimSpace(getenv("DATABASE_URL"))}
	if cfg.DatabaseURL == "" {
		check(errors.New("DATABASE_URL is not set"))
	}

	at := strings.TrimSpace(getenv("CLEANUP_AT"))
	if at == "" {
		at = DefaultCleanupAt
	}
	cfg.CleanupAt, err = scheduler.ParseClocks(at)
	if err != nil {
		check(fmt.Errorf("CLEANUP_AT: %w", err))
	}
	cfg.RunOnStart, err = envBool(getenv, "RUN_ON_START", false)
	check(err)

	cfg.Batch.Size, err = envPositiveInt(getenv, "CLEANUP_BATCH_SIZE", DefaultBatchSize)
	check(err)
	cfg.Batch.Pause, err = envDuration(getenv, "CLEANUP_BATCH_PAUSE", DefaultBatchPause)
	check(err)

	cfg.Retention.MessageRetentionDays, err = envPositiveInt(getenv, "MESSAGE_RETENTION_DAYS", DefaultMessageRetentionDays)
	check(err)
	cfg.Retention.ConversationRetentionDays, err = envPositiveInt(getenv, "CONVERSATION_RETENTION_DAYS", DefaultConversationRetentionDays)
	check(err)
	cfg.Retention.Batch = cfg.Batch

	cfg.SessionCleanupInterval, err = envInterval(getenv, "SESSION_CLEANUP_INTERVAL", DefaultSessionCleanupInterval)
	check(err)

	cfg.StatusUpdateInterval, err = envInterval(getenv, "STATUS_UPDATE_INTERVAL", DefaultStatusUpdateInterval)
	check(err)
	cfg.Status.OnlineWindow, err = envDuration(getenv, "STATUS_ONLINE_WINDOW", DefaultStatusOnlineWindow)
	check(err)
	cfg.Status.AwayWindow, err = envDuration(getenv, "STATUS_AWAY_WINDOW", DefaultStatusAwayWindow)
	check(err)
	if cfg.Status.OnlineWindow <= 0 || cfg.Status.AwayWindow <= cfg.Status.OnlineWindow {
		check(fmt.Errorf("STATUS_ONLINE_WINDOW (%s) must be greater than zero and less than STATUS_AWAY_WINDOW (%s)",
			cfg.Status.OnlineWindow, cfg.Status.AwayWindow))
	}
	cfg.Status.Batch = cfg.Batch

	return cfg, errors.Join(errs...)
}

// envPositiveInt returns the value of the variable key as an integer, or
// def if it is unset. It returns an error unless the value is a whole
// number of at least 1. Zero is rejected on purpose: a retention period of
// zero days would delete every message.
func envPositiveInt(getenv func(string) string, key string, def int) (int, error) {
	v := strings.TrimSpace(getenv(key))
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("%s: must be a whole number >= 1, got %q", key, v)
	}
	return n, nil
}

// envDuration returns the value of the variable key parsed by
// time.ParseDuration, or def if it is unset. Negative durations are an
// error.
func envDuration(getenv func(string) string, key string, def time.Duration) (time.Duration, error) {
	v := strings.TrimSpace(getenv(key))
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("%s: invalid duration %q (examples: 100ms, 5m, 1h)", key, v)
	}
	return d, nil
}

// envInterval is like envDuration for a job interval: zero disables the
// job, and any other value must be at least MinInterval.
func envInterval(getenv func(string) string, key string, def time.Duration) (time.Duration, error) {
	d, err := envDuration(getenv, key, def)
	if err != nil {
		return 0, err
	}
	if d != 0 && d < MinInterval {
		return 0, fmt.Errorf("%s: %s is too short (minimum %s, or 0 to disable)", key, d, MinInterval)
	}
	return d, nil
}

// envBool returns the value of the variable key parsed by
// strconv.ParseBool, or def if it is unset.
func envBool(getenv func(string) string, key string, def bool) (bool, error) {
	v := strings.TrimSpace(getenv(key))
	if v == "" {
		return def, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("%s: must be true or false, got %q", key, v)
	}
	return b, nil
}
