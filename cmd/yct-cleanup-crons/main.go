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

// Command yct-cleanup-crons runs the scheduled database jobs for the
// Yukthi Chat (YCT) PostgreSQL database:
//
//	retention        daily at CLEANUP_AT       old messages, empty old conversations
//	session-cleanup  SESSION_CLEANUP_INTERVAL  expired sessions
//	status-update    STATUS_UPDATE_INTERVAL    users.account_status from last_seen_at
//
// It is configured entirely through environment variables (see the README)
// and runs until it receives SIGINT or SIGTERM. File records
// (conversation_files) are never deleted.
//
// Usage:
//
//	DATABASE_URL=postgres://user:pass@host:5432/db yct-cleanup-crons
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // embed the time zone database so TZ works in any image

	"github.com/Yukthi-Systems/YCT-Cleanup-Crons/internal/app"
	"github.com/Yukthi-Systems/YCT-Cleanup-Crons/internal/config"
	"github.com/Yukthi-Systems/YCT-Cleanup-Crons/internal/database"
)

// version is the release version, set at build time with
// -ldflags "-X main.version=v1.2.3".
var version = "dev"

// main loads the configuration, connects to PostgreSQL and runs the jobs
// until a termination signal arrives. It exits with status 1 only when the
// configuration is invalid; database errors are logged and retried.
func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	cfg, err := config.Load(os.Getenv)
	if err != nil {
		slog.Error("Invalid configuration", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := database.NewPool(ctx, cfg.DatabaseURL, app.MaxConns)
	if err != nil {
		slog.Error("Invalid DATABASE_URL", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	if err := database.Ping(ctx, pool, 10*time.Second); err != nil {
		slog.Error("Database is not reachable yet; jobs will retry on schedule", "error", err, "alert", true)
	} else {
		slog.Info("Connected to database")
	}

	slog.Info("Starting YCT cleanup crons",
		"version", version,
		"tz", time.Local.String(),
		"message_retention_days", cfg.Retention.MessageRetentionDays,
		"conversation_retention_days", cfg.Retention.ConversationRetentionDays,
		"status_online_window", cfg.Status.OnlineWindow.String(),
		"status_away_window", cfg.Status.AwayWindow.String(),
		"batch_size", cfg.Batch.Size)

	app.Run(ctx, cfg, pool)
	slog.Info("Shut down cleanly")
}
