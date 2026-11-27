# HyperLocall

Hyperlocal commerce, services and delivery for Indian towns: one customer app for 17 services,
a partner app for stores and professionals, a pilot (delivery) app, an admin console and a
public website, on one Go backend.

- The plan: [docs/MASTER_PROMPT.md](docs/MASTER_PROMPT.md)
- Where the build stands: [docs/PROGRESS.md](docs/PROGRESS.md)
- Rules for every change: [CLAUDE.md](CLAUDE.md)

## Run the backend on this PC
```
docker compose -f deploy/compose.dev.yml up -d     # PostgreSQL + PostGIS (55440), Valkey (6390)
cd server
go run ./cmd/api                                   # http://localhost:8080/readyz
go test ./...                                      # real database tests
```
