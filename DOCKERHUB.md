# YCT Cleanup Crons

Scheduled cleanup and presence jobs for the Yukthi Chat (YCT) PostgreSQL database.

| Job | Default schedule | What it does |
|---|---|---|
| retention | daily 04:00 (`TZ`) | Deletes messages older than 90 days (replies cascade) and empty conversations older than 90 days. |
| session-cleanup | every 1h | Deletes expired sessions. |
| status-update | every 5m | Sets `account_status` ONLINE / AWAY / OFFLINE from `last_seen_at`; never changes DND. |

**File records (`conversation_files`) are never deleted.** Conversations that still own files are skipped.

## Usage

```bash
docker run -d --name yct-cleanup-crons --env-file .env --restart unless-stopped \
  rjyspl/yct-cleanup-crons:latest
```

Only `DATABASE_URL` is required. All settings, with defaults:

| Variable | Default |
|---|---|
| `DATABASE_URL` | required |
| `TZ` | `UTC` |
| `CLEANUP_AT` | `04:00` |
| `RUN_ON_START` | `false` |
| `MESSAGE_RETENTION_DAYS` | `90` |
| `CONVERSATION_RETENTION_DAYS` | `90` |
| `SESSION_CLEANUP_INTERVAL` | `1h` (`0` disables) |
| `STATUS_UPDATE_INTERVAL` | `5m` (`0` disables) |
| `STATUS_ONLINE_WINDOW` | `5m` |
| `STATUS_AWAY_WINDOW` | `1h` |
| `CLEANUP_BATCH_SIZE` | `5000` |
| `CLEANUP_BATCH_PAUSE` | `100ms` |

Failures are logged at `ERROR` with `"alert": true`; the container keeps running and retries at the next run.

Source, documentation and issues: https://github.com/Yukthi-Systems/YCT-Cleanup-Crons

License: GPL-3.0. Copyright © 2026 Yukthi Systems Private Limited.
