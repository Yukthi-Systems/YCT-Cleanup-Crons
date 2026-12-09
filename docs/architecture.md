# Architecture

This page explains how YCT Cleanup Crons works inside. For setup and configuration, see the
[README](../README.md).

## Components

```mermaid
flowchart LR
    M[cmd/yct-cleanup-crons] --> CF[config]
    M --> DBP[database]
    M --> A[app]
    A --> SC[scheduler]
    A --> J[jobs]
    J --> PG[(PostgreSQL)]
```

| Package | Responsibility |
|---|---|
| `cmd/yct-cleanup-crons` | Starts the service: loads config, opens the pool, runs the app, handles shutdown. |
| `internal/config` | Reads and validates environment variables. |
| `internal/database` | Creates the `pgx` connection pool. |
| `internal/app` | Gives each enabled job its own scheduler loop and logs a summary of every run. |
| `internal/scheduler` | Works out the next run time (daily at HH:MM, or every N minutes) and waits for it. |
| `internal/jobs` | The jobs themselves: SQL, batching and locking. |

## What happens in one run

Every job follows the same pattern:

```mermaid
flowchart TD
    A[Take a connection] --> B{Got the job's lock?}
    B -->|No: another replica is running it| S[Skip and log a warning]
    B -->|Yes| C[Change up to 5,000 rows]
    C --> D{Any rows changed?}
    D -->|Yes| C
    D -->|No| E[Next step, or release lock]
    E --> F[Log one summary line]
```

- **Lock**: `pg_try_advisory_lock` with a key unique to each job. Different jobs never block each other.
- **Batches**: each statement changes at most `CLEANUP_BATCH_SIZE` rows and commits on its own.
- **Errors**: a failing step is logged with `"alert": true`; the next step still runs and the job tries again at
  its next scheduled time.
- **Overlap**: a job never overlaps itself. If a run takes longer than its interval, the next run starts right
  after it.

## How files are protected

`conversation_files` references `conversations` with `ON DELETE CASCADE`, so deleting a conversation would delete
its files. The retention job avoids that:

```mermaid
sequenceDiagram
    participant J as retention job
    participant DB as PostgreSQL
    J->>DB: BEGIN
    J->>DB: Lock old conversations with no messages, members or files
    J->>DB: Delete them, checking "no messages, members or files" again
    J->>DB: COMMIT
```

Locking first means a file upload that starts during the cleanup has to wait. When it continues, the conversation
is gone, so the upload is rejected instead of the file being deleted later by the cascade. If the upload got there
first, the re-check sees the file and the conversation is kept.

## How the status update avoids churn

The status job updates a user only when the new status differs from the stored one, and never when the status is
`DND`. Both checks run twice: once to pick the batch, and again on each row as it is updated. If a user switches
to DND or comes online while the job runs, PostgreSQL re-checks the row and leaves it alone.
