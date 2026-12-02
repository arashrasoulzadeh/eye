## Dev overrides
- Storage: SQLite (GORM) for dev; TimescaleDB for prod. No Docker required.
- API: grpc-gateway (google.golang.org/grpc + grpc-ecosystem/grpc-gateway) auto-generates REST from proto.
- ORM: GORM for all DB access.

## Remaining work

The original phase checklist has been completed and retired. All remaining actionable work is tracked in [todo.md](todo.md); do not maintain a second checklist here.

## Workflow rule
- After completing each checkbox: run required tests, commit, push.

## TDD Rule (MANDATORY)
- Every code change must be test-driven: write failing test first, then implementation, then refactor.
- All tests live under `test/` directories (server/test, web-sdk/test, admin/test).
- No code merged without passing tests.
- After each todo.md checkbox: run tests, commit, push, then remove the completed task from todo.md.
