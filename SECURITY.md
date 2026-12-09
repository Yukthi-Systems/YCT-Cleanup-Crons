# Security Policy

## Supported Versions

Only the latest release (the `latest` Docker image and the most recent tag) receives security fixes.

| Version | Supported |
| --- | --- |
| latest | ✅ |
| older | ❌ |

## Reporting a Vulnerability

**Please do not open a public GitHub issue for security vulnerabilities.**

Report it privately, either through
[GitHub private vulnerability reporting](https://github.com/Yukthi-Systems/YCT-Cleanup-Crons/security/advisories/new)
or by emailing **<a href="mailto:connect@yukthi.com">connect@yukthi.com</a>** with:

- A description of the vulnerability and its potential impact.
- Steps to reproduce it (a proof of concept is welcome).
- The affected version.

You can expect an initial response within **5 business days**. We will work with you to understand and validate
the issue, agree on a disclosure timeline, and credit you in the fix (unless you prefer to remain anonymous).

## Scope

This policy covers the code in this repository and the official Docker images published as
[`rjyspl/yct-cleanup-crons`](https://hub.docker.com/r/rjyspl/yct-cleanup-crons).
Vulnerabilities in third-party dependencies should be reported upstream, though we are glad to hear about them so
we can update `go.mod`.

## Operational Guidance

- Provide `DATABASE_URL` through environment variables or a secrets manager. Never commit it; `.env` is
  git-ignored for this reason.
- Use a dedicated database role for this service with only the privileges it needs: `SELECT` and `DELETE` on
  `messages`, `conversations` and `sessions`; `UPDATE` on `conversations` (required by `SELECT … FOR UPDATE`);
  `SELECT` and `UPDATE (account_status, updated_at)` on `users`; `SELECT` on `conversation_members` and
  `conversation_files`. It needs no privileges to change `conversation_files`.
- Use `sslmode=require` (or `verify-full`) when the database is reached over a network.
