# YCT Cleanup Crons

**Scheduled cleanup and presence jobs for the Yukthi Chat (YCT) PostgreSQL database.**


[![License: GPL v3](https://img.shields.io/badge/License-GPLv3-blue.svg)](LICENSE)
[![Go Version](https://img.shields.io/badge/Go-1.25-00ADD8?logo=go)](https://go.dev/)
[![Discord](https://img.shields.io/badge/Discord-Join%20us-5865F2?logo=discord&logoColor=white)](https://discord.com/invite/2BS7Z4FhJ)

- [About](#about)
- [Features](#features)
- [How It Works](#how-it-works)
- [Quick Start](#quick-start)
- [Configuration](#configuration)
- [Data Safety: File Records Are Never Deleted](#data-safety-file-records-are-never-deleted)
- [Building from Source](#building-from-source)
- [Testing](#testing)
- [Project Layout](#project-layout)
- [Deployment Notes](#deployment-notes)
- [Contributing](#contributing)
- [Community](#community)
- [License](#license)

---

## About

YCT Cleanup Crons is a small, single-binary Go service that keeps the Yukthi Chat database tidy. It runs three
jobs on a schedule: it deletes old messages and empty conversations, removes expired sessions, and keeps each
user's online status up to date.

It talks to PostgreSQL with plain SQL (no ORM), is configured entirely through environment variables, writes
structured JSON logs, and is designed to run as its own container next to the chat application.

## Features

- **Three independent jobs**, each on its own schedule, connection and lock:

  | Job | Default schedule | What it does |
  |---|---|---|
  | `retention` | daily at **04:00** | Deletes messages older than 90 days, then empty conversations older than 90 days. |
  | `session-cleanup` | every **1 hour** | Deletes sessions whose `expires_at` has passed. |
  | `status-update` | every **5 minutes** | Sets `account_status` to ONLINE, AWAY or OFFLINE from `last_seen_at`. Never touches DND. |

- **File records are never deleted** — guaranteed by design and enforced by tests.
- **Batched deletes and updates** (5,000 rows per statement by default), so no long transactions or table locks.
- **Safe to run more than once**: a PostgreSQL advisory lock per job stops two replicas running the same job.
- **Never crashes on a bad run**: failures are logged with `"alert": true` and retried at the next run.
- **Status updates write only what changed**: no full-table rewrite every five minutes.
- **Configurable without a rebuild**: change an environment variable and restart.

## How It Works

```mermaid
flowchart LR
    S([Scheduler]) -->|daily 04:00| R[retention]
    S -->|every 1h| C[session-cleanup]
    S -->|every 5m| U[status-update]
    R --> DB[(PostgreSQL)]
    C --> DB
    U --> DB
```

**retention** — runs two steps in order:

```mermaid
flowchart TD
    A[Delete messages older than 90 days] --> B{Conversation older than 90 days<br/>with no messages, members or files?}
    B -->|Yes| D[Delete conversation]
    B -->|No| K[Keep conversation]
```

Replies are deleted together with their parent message (`parent_message_id ON DELETE CASCADE`), including recent
replies under an old parent.

**status-update** — decides each user's status:

```mermaid
flowchart TD
    A{Status is DND?} -->|Yes| K[Leave unchanged]
    A -->|No| B{Seen in the last 5 min?}
    B -->|Yes| ON[ONLINE]
    B -->|No| C{Seen in the last hour?}
    C -->|Yes| AW[AWAY]
    C -->|No| OFF[OFFLINE]
```

Only users whose status actually changes are written, and `updated_at` changes only for them.

More detail, including how batching and locking work, is in [docs/architecture.md](docs/architecture.md).

## Quick Start

**Prerequisites:** Docker, and a PostgreSQL database with the Yukthi Chat schema.

```bash
git clone https://github.com/Yukthi-Systems/YCT-Cleanup-Crons.git
cd YCT-Cleanup-Crons

cp .env.example .env      # then set DATABASE_URL (and TZ) in .env
docker compose up -d
docker logs -f yct-cleanup-crons
```

Or run the published image directly:

```bash
docker run -d --name yct-cleanup-crons --env-file .env --restart unless-stopped \
  rjyspl/yct-cleanup-crons:latest
```

> [!IMPORTANT]
> Keep `DATABASE_URL` in `.env` or a secrets manager. `.env` is git-ignored; never commit real credentials.

## Configuration

All configuration is through environment variables. Only `DATABASE_URL` is required. See
[`.env.example`](.env.example) for a ready-to-copy file.

| Variable | Default | Description |
|---|---|---|
| `DATABASE_URL` | — (required) | PostgreSQL connection string. Percent-encode special characters in the password. |
| `TZ` | `UTC` | Time zone for `CLEANUP_AT`, e.g. `Asia/Kolkata`. |
| `CLEANUP_AT` | `04:00` | Time(s) of day for the retention job, `HH:MM` 24h, comma-separated for several. |
| `RUN_ON_START` | `false` | Also run the retention job once at startup. |
| `MESSAGE_RETENTION_DAYS` | `90` | Delete messages older than this many days (≥ 1). |
| `CONVERSATION_RETENTION_DAYS` | `90` | Delete empty conversations older than this many days (≥ 1). |
| `SESSION_CLEANUP_INTERVAL` | `1h` | How often expired sessions are deleted. `0` disables; minimum `1m`. |
| `STATUS_UPDATE_INTERVAL` | `5m` | How often `account_status` is refreshed. `0` disables; minimum `1m`. |
| `STATUS_ONLINE_WINDOW` | `5m` | Seen within this → `ONLINE`. Must be less than `STATUS_AWAY_WINDOW`. |
| `STATUS_AWAY_WINDOW` | `1h` | Seen within this → `AWAY`; otherwise `OFFLINE`. |
| `CLEANUP_BATCH_SIZE` | `5000` | Maximum rows changed per statement (all jobs). |
| `CLEANUP_BATCH_PAUSE` | `100ms` | Pause between batches; `0s` disables it. |

Invalid values (for example `MESSAGE_RETENTION_DAYS=0` or `STATUS_UPDATE_INTERVAL=5s`) stop the service at
startup with a clear error, instead of silently falling back to a default.

### Logs and alerting

Logs are JSON on stdout. Each run logs one line with its counts:

```json
{"level":"INFO","msg":"Job finished","job":"retention","messages_deleted":18234,"conversations_deleted":12,"duration":"4.21s"}
```

Failures are logged at `ERROR` with `"alert": true`. Point your alerting at `level=ERROR AND alert=true`.

## Data Safety: File Records Are Never Deleted

**No job ever deletes a `conversation_files` record, whatever its age.**

- No statement in this project deletes, updates or truncates `conversation_files`. A unit test scans the code and
  fails if one is added.
- Deleting a conversation would delete its files (`ON DELETE CASCADE`), so the retention job **skips every
  conversation that still has a file**.
- The retention job locks candidate conversations and re-checks them before deleting, so a file uploaded during a
  cleanup is never lost.

## Building from Source

Requires **Go 1.25+**.

```bash
make build                    # builds ./bin/yct-cleanup-crons
export DATABASE_URL="postgres://USER:PASSWORD@HOST:5432/DBNAME?sslmode=require"
RUN_ON_START=true ./bin/yct-cleanup-crons
```

Build the Docker image locally with `make docker-build`. Run `make help` for all targets.

## Testing

```bash
make check                    # gofmt check, go vet, unit tests (race detector on)

# Integration tests need a PostgreSQL you can create schemas in:
export TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable"
make test-integration
```

Integration tests create a temporary schema from
[`internal/jobs/testdata/schema.sql`](internal/jobs/testdata/schema.sql) and drop it afterwards. They cover the
retention boundary, reply cascades, the empty-conversation rule, file preservation, session cleanup, status
transitions, batching and locking. CI runs only the unit tests, so run these locally before opening a pull request.

## Project Layout

```text
.
├── cmd/yct-cleanup-crons/   # main package: wiring only
├── internal/
│   ├── app/                 # connects jobs to schedules, logs each run
│   ├── config/              # environment variable loading and validation
│   ├── database/            # PostgreSQL connection pool
│   ├── jobs/                # the jobs, their SQL and integration tests
│   └── scheduler/           # daily and interval scheduling
├── Dockerfile               # container image build
├── docker-compose.yml       # Docker Compose example
├── docs/                    # architecture notes
└── .github/                 # CI and Docker workflows, issue and PR templates
```

## Deployment Notes

- **Run it as its own container**, not inside the chat application. Cleanup never competes with request handling,
  and settings change with a restart of this container only. Extra replicas are harmless thanks to the per-job
  locks.
- **Use a least-privilege database role** — see [SECURITY.md](SECURITY.md#operational-guidance).
- **Add indexes** in the chat application's migrations, or each batch scans whole tables:

  ```sql
  CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_messages_created_at   ON messages (created_at);
  CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_messages_conversation ON messages (conversation_id);
  CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_sessions_expires_at   ON sessions (expires_at);
  CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_files_conversation    ON conversation_files (conversation_id);
  ```

## Contributing

Contributions are welcome! Please read [CONTRIBUTING.md](CONTRIBUTING.md) for the development workflow and coding
standards, and use the [issue templates](.github/ISSUE_TEMPLATE) to report bugs or request features. Everyone
taking part is expected to follow our [Code of Conduct](CODE_OF_CONDUCT.md).

Found a security issue? Please follow [SECURITY.md](SECURITY.md) instead of opening a public issue.

See [CHANGELOG.md](CHANGELOG.md) for release history.

## Community

- **Email**: <a href="mailto:connect@yukthi.com">connect@yukthi.com</a>
- **Discord**: <a href="https://discord.com/invite/2BS7Z4FhJ" target="_blank" rel="noopener noreferrer">Join our server</a>

## License

This project is licensed under the **GNU General Public License v3.0** — see [LICENSE](LICENSE) for details.

<sub>Copyright &copy; 2026 Yukthi Systems Private Limited</sub>
