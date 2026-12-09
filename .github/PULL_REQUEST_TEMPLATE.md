## Description

<!-- What does this PR change, and why? -->

## Related Issue

<!-- e.g. Closes #123 -->

## Type of Change

- [ ] Bug fix
- [ ] New feature
- [ ] New job
- [ ] Refactoring (no behavior change)
- [ ] Documentation
- [ ] CI / build / tooling
- [ ] Breaking change (configuration or behavior changes for existing deployments)

## Affected Area

- [ ] retention job
- [ ] session-cleanup job
- [ ] status-update job
- [ ] Configuration
- [ ] Scheduler / app wiring
- [ ] Docker image / deployment
- [ ] Repository-wide (README, CI, templates)

## How Has This Been Tested?

<!-- e.g. `make check`, `make test-integration` against PostgreSQL 16, manual run with RUN_ON_START=true -->

## Checklist

- [ ] I ran `make check` (gofmt, go vet, unit tests) and it passes.
- [ ] I ran `make test-integration` if I changed any SQL or job behavior.
- [ ] Every new or changed function has a doc comment ([Go doc comments](https://go.dev/doc/comment)).
- [ ] I updated `README.md`, `.env.example` and `CHANGELOG.md` if configuration or behavior changed.
- [ ] No job deletes or modifies `conversation_files` records.
- [ ] I did not add hardcoded credentials or secrets.
- [ ] I have read the [Code of Conduct](../blob/main/CODE_OF_CONDUCT.md).
