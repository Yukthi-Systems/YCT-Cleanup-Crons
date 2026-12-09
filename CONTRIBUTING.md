# Contributing to YCT Cleanup Crons

Thanks for your interest in contributing! Bug fixes, new jobs, documentation and tests are all welcome.

## Code of Conduct

This project follows a [Code of Conduct](CODE_OF_CONDUCT.md). By participating, you are expected to uphold it.

## Getting Started

1. **Fork** the repository and clone your fork.
2. Install **Go 1.25+** and, for the integration tests, have a **PostgreSQL 14+** instance you can create
   schemas in (a local Docker container is fine).
3. Check that everything builds and passes:

   ```bash
   make check                      # gofmt, go vet, unit tests
   export TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable"
   make test-integration           # plus the PostgreSQL integration tests
   ```

Run `make help` to see every target.

## Project Layout

The repository follows the [standard Go project layout](https://github.com/golang-standards/project-layout):

| Path | Contents |
|---|---|
| `cmd/yct-cleanup-crons/` | `main` package: wiring only, no logic. |
| `internal/app/` | Connects jobs to their schedules and logs each run. |
| `internal/config/` | Loads and validates environment variables. |
| `internal/database/` | PostgreSQL connection pool. |
| `internal/jobs/` | The jobs and their SQL. Integration tests and `testdata/schema.sql` live here. |
| `internal/scheduler/` | Daily and interval scheduling (standard library only). |
| `Dockerfile` | Container image build. |
| `docker-compose.yml` | Docker Compose example. |
| `docs/` | Architecture notes and diagrams. |

## Development Workflow

1. Create a branch from `main`:
   ```bash
   git checkout -b fix/short-description
   ```
2. Make your change. Keep pull requests focused: one logical change per PR.
3. Add or update tests. Changes to SQL or job behavior need an integration test.
4. Run `make check` and, if you touched SQL, `make test-integration`.
5. Update `README.md`, `.env.example` and `CHANGELOG.md` if configuration or behavior changed.
6. Write clear commit messages ([Conventional Commits](https://www.conventionalcommits.org/) style is
   appreciated, e.g. `fix(status): keep DND during concurrent updates`).
7. Open a pull request against `main` using the [pull request template](.github/PULL_REQUEST_TEMPLATE.md).

## Coding Standards

- Follow [Effective Go](https://go.dev/doc/effective_go) and keep the code `gofmt`-clean.
- **Every function has a doc comment**, written the way the Go standard library does it: a full sentence that
  starts with the function's name and says what it does, its results and its error cases
  ([Go doc comments](https://go.dev/doc/comment)). Every package has a package comment.
- Raw SQL only, through `pgx`. Every statement that changes rows must be **batched** (a `LIMIT $n`
  subquery) so no transaction stays open for long.
- Configuration comes **only from environment variables**, with a safe default where one exists. Malformed
  values must be an error, never silently replaced by a default.
- A failing job must never stop the service: return errors to `Job.Run`, which logs them with
  `"alert": true`.
- No hardcoded credentials, hostnames or connection strings anywhere, including tests and examples.

### Data-safety rules

These are part of the project's contract with its users. Pull requests that break them will not be merged:

- **No job may delete or modify `conversation_files` records.** A unit test scans the `jobs` package for such
  statements.
- Any statement that deletes `conversations` must exclude conversations that still own files, because
  `conversation_files` references `conversations` with `ON DELETE CASCADE`.
- The status job must never change a user whose status is `DND`.

## Reporting Bugs & Requesting Features

Please use the [issue templates](.github/ISSUE_TEMPLATE) so we have the information we need. For security
vulnerabilities, follow [SECURITY.md](SECURITY.md) instead of opening a public issue.

## Questions?

- Email: <a href="mailto:connect@yukthi.com">connect@yukthi.com</a>
- Discord: <a href="https://discord.com/invite/2BS7Z4FhJ" target="_blank" rel="noopener noreferrer">Join our server</a>
