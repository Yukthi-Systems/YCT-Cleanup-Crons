# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [1.0.0]

### Added

- `retention` job: daily deletion of messages older than `MESSAGE_RETENTION_DAYS` and of empty conversations
  older than `CONVERSATION_RETENTION_DAYS`. Conversations that still own files are never deleted.
- `session-cleanup` job: hourly deletion of expired sessions.
- `status-update` job: derives `users.account_status` (ONLINE / AWAY / OFFLINE) from `last_seen_at` every five
  minutes; never changes DND and writes only rows whose status changes.
- Batched statements, a per-job PostgreSQL advisory lock, and structured JSON logs with `"alert": true` on
  failures.
- Configuration through environment variables, Docker image, Docker Compose example and CI.
