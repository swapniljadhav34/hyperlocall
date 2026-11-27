# Dependencies and why each one is here

Rule (CLAUDE.md): prefer few, well-known packages; add one only with a clear reason, written here.
Licences are checked when a package is added and again at release.

## Go server (`server/go.mod`, Go 1.27.4)
| Package | Version | Licence | Why |
|---|---|---|---|
| `github.com/jackc/pgx/v5` | v5.13.0 | MIT | The standard, fastest PostgreSQL driver for Go; connection pool, COPY, rich types. Used everywhere the server reads or writes data. |
| `github.com/redis/go-redis/v9` | v9.24.0 | BSD-2 | Talks to Valkey (Redis-compatible): shared cache, rate limits, live locations, stock holds, pub/sub between servers. |
| `github.com/golang-jwt/jwt/v5` | v5.3.1 | MIT | Signs and checks the 15-minute access tokens (HS256 only; other algorithms refused). The most used, audited JWT library for Go. |
| `golang.org/x/crypto` | v0.59.0 | BSD-3 | Argon2id for admin passwords (the Go team's own implementation). |
| `golang.org/x/sync` | v0.25.0 | BSD-3 | `singleflight`: identical maps questions arriving together share one paid call. |
| `github.com/coder/websocket` | v1.8.15 | ISC | The realtime WebSocket (`/v1/stream`): small, no dependencies, context-aware, origin checks built in. Ported with the current project's hub. |

Indirect (pulled in by the two above, not used directly): `jackc/pgpassfile`, `jackc/pgservicefile`,
`jackc/puddle/v2`, `cespare/xxhash/v2`, `go.uber.org/atomic`, `golang.org/x/sys`,
`golang.org/x/text`.

## Developer tools (not linked into the server)
| Tool | Version | Licence | Why |
|---|---|---|---|
| `sqlc` (Docker image `sqlc/sqlc`) | 1.30.0 | MIT | Generates type-safe Go from plain SQL queries for modules with fixed queries (MASTER_PROMPT 5.1). Run through Docker so no C compiler is needed on Windows. |
| `govulncheck` (`golang.org/x/vuln`) | latest | BSD-3 | Official Go vulnerability scanner; must be clean before a milestone ends. |

## Containers (development)
| Image | Licence | Why |
|---|---|---|
| `postgis/postgis:16-3.4` | PostgreSQL licence / GPL-2 (PostGIS, used as a separate server) | The database with spatial queries (distances, zones). |
| `valkey/valkey:8-alpine` | BSD-3 | Redis-compatible cache under a permissive licence. |
