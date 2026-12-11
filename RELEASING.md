# Building the Cyan backend runtime

The Go server embeds a static Svelte dashboard. Build the dashboard before compiling the server.
Node.js is needed only for dashboard/release builds; installed backends run without Node or Go.

```sh
cd dashboard
npm ci
npm run check
cd ..
go test ./...
node scripts/release.mjs
```

The release script builds the dashboard, compiles `cyan-server` and `cyan-setup` for your platform,
and writes them into `dist/<os>_<architecture>/`. Pass that directory to the CLI's `--binary-dir`.
Use `node scripts/release.mjs --all` for all four supported macOS/Linux amd64/arm64 targets.

`dist/assets/` contains individually downloadable binaries named, for example,
`cyan-server_linux_amd64` and `cyan-setup_linux_amd64`, together with `SHA256SUMS`.
The CLI downloads these from this repository's GitHub releases and verifies hashes before installation.
Publish `v0.1.0` to make the CLI's initial default release available. No release is published by running
the local build script. The GitHub workflow publishes when a `v*` tag is pushed; manual workflow runs
only upload build artifacts.

Runtime configuration additions:

| Flag | Environment | Default |
| --- | --- | --- |
| `--host` | `GB_HOST` | `127.0.0.1` |
| `--pg-data-path` | `GB_PG_DATA_PATH` | `<data-dir>/data` |
| `--pg-runtime-path` | `GB_PG_RUNTIME_PATH` | `<data-dir>/runtime` |

The CLI stores persistent Postgres data in `backend/data/postgres`, generated credentials in
`backend/data/runtime/credentials.json`, and replaceable Postgres executables in `backend/runtime/postgres`.
First-admin setup accepts `GB_ADMIN_EMAIL` and `GB_ADMIN_PASSWORD` to avoid passwords in process arguments.
Server readiness includes `X-Cyan-Instance` when `GB_INSTANCE_ID` is supplied by the CLI.

Upgrade targets expose `cyan-setup --runtime-info`, a side-effect-free JSON compatibility probe, and
`cyan-setup --migrate-only`, which bootstraps and applies migrations without seeding or admin creation.
The CLI checks the upgrade protocol, configuration version, and embedded Postgres major version before
stopping an installation. Do not change Postgres major versions as an ordinary runtime upgrade.
After rebuilding, test an installation with `cyan backend upgrade --backend-version v0.2.0 --binary-dir
/absolute/path/to/dist/platform`; add `--force` to replace a build already labelled with that version.

For source development, run `go run ./cmd/setup`, then `go run ./cmd/server`. The server does not create
the first admin. For a separately running Vite dashboard, `npm run dev` proxies API requests to
`127.0.0.1:8080`; override `VITE_API_BASE` when using another API address. Production builds use the
same origin by default. A server compiled without dashboard assets returns a clear 503 at dashboard
routes; API routes remain available.

Dashboard build configuration follows the official [SvelteKit SPA guide](https://svelte.dev/docs/kit/single-page-apps).

## MVP APIs and configuration

Migration `0004_mvp.sql` adds account-action tokens, email verification, and file metadata. New
internal tables are excluded from generic schema/record APIs. Existing unspecified collection
operations now require an admin. Non-admin clients must omit ownership fields: owner-create rules
assign them, and ownership fields cannot be modified through other non-admin write rules.
Ownership is checked in SQL for updates, deletes, and protected file access.

### Record queries and validation

`GET /api/notes` returns an array with a default page size of 50, capped at 200. Pagination headers
are `X-Total-Count`, `X-Page`, `X-Per-Page`, and `X-Total-Pages`. Request an object response with:

```text
GET /api/notes?envelope=true&page=1&perPage=20&sort=-score,title
```

The response has `items`, `page`, `perPage`, `totalItems`, and `totalPages`. Owner rules constrain both
records and totals. Sort accepts up to three column names, with `-` for descending; ID breaks ties.
`q` searches text fields. `filter` is a URL-encoded JSON object, for example:

```json
{"score":{"gte":2},"title":{"contains":"hello"}}
```

Operators: `eq`, `ne`, `gt`, `gte`, `lt`, `lte`, `contains`, `in` (up to 20 values), and `isnull`
(boolean). Filters are ANDed, with one operator per field and up to ten fields. Queries use validated
column names and bound values, with a five-second query deadline. Unknown query parameters, invalid
pagination, duplicate parameters, and malformed filters return 400. Password hashes are not queryable.

Writes reject unknown/protected columns, incorrect scalar types, malformed UUIDs/dates, and required
fields omitted on creation. Create columns with `required: true` for SQL NOT NULL. Existing database
constraints still apply. JSON bodies are limited to 1 MiB and exactly one JSON value.

### Password recovery and email verification

Configure the server environment (the CLI inherits these variables):

```text
GB_SMTP_HOST=smtp.example.com
GB_SMTP_PORT=587
GB_SMTP_FROM=accounts@example.com
GB_SMTP_USER=...
GB_SMTP_PASSWORD=...
GB_PUBLIC_URL=https://api.example.com
```

SMTP uses STARTTLS with certificate verification, or implicit TLS on port 465. For a local test SMTP server only, set
`GB_SMTP_ALLOW_INSECURE=true`; do not use it for public deployment. SMTP credentials are never
returned through the dashboard. The backend serves public confirmation forms at `/account/reset`
and `/account/verify`. Links carry tokens in URL fragments, which the page removes before confirming.

| Endpoint (POST) | JSON body |
| --- | --- |
| `/api/auth/password/reset/request` | `{"email":"person@example.com"}` |
| `/api/auth/password/reset/confirm` | `{"token":"...","new_password":"..."}` |
| `/api/auth/email/verification/request` | `{"email":"person@example.com"}` |
| `/api/auth/email/verification/confirm` | `{"token":"..."}` |

Request endpoints always return the same 202 response and queue delivery to avoid exposing account
existence through SMTP timing. The in-process queue is bounded and is not durable across shutdowns;
users can request another email. Errors are logged without tokens. Each account/purpose has a one-minute
cooldown. Reset links expire in 30 minutes; verification links expire in one hour. Only token hashes
are stored. Confirmation is single-use and transactional; password resets revoke all user sessions.
Password changes invalidate outstanding reset links, and disabled accounts cannot redeem links.

Auth settings include `require_email_verification`, default false. Configure email before enabling it.
When enabled, registration queues verification email; unverified accounts cannot sign in or validate
existing sessions. User responses include `email_verified`. Without SMTP, request endpoints remain
generic but cannot deliver mail. Configure and test mail delivery before enabling these workflows.
Auth POST endpoints have a peer-IP limit of 30 requests/minute. Behind a reverse proxy, apply per-client
limits there too; Cyan does not trust arbitrary forwarded-IP headers.
For HTTPS deployments, set `GB_COOKIE_SECURE=true` so admin session cookies are only sent over HTTPS.
Admin cookie writes from browser origins outside the server origin/CORS allowlist are rejected.
Reverse proxies should preserve the original Host header for same-origin dashboard requests.

### Local file fields

Create a collection column with `{"name":"attachment","type":"FILE"}`. It is a nullable TEXT column
backed by file metadata, protected by default, with a 5 MiB default limit. Upload after creating a record:

```text
POST   /api/notes/123/files/attachment   multipart/form-data: file=<one file>
GET    /api/notes/123/files/attachment
DELETE /api/notes/123/files/attachment
```

Upload and removal require the record's update permission; protected downloads require read permission.
Owner rules are rechecked against the record. Generic JSON writes cannot assign file IDs. All downloads
use attachment disposition and nosniff; filenames do not determine disk paths. Replacing/removing files
deletes the previous bytes; deleting records or collections cleans their tracked files. Filesystem
cleanup after a process crash may require manual orphan-file maintenance.

Admins configure an existing TEXT/FILE column with `PUT /tables/notes/files/attachment`:

```json
{"protected":true,"max_bytes":5242880,"mime_types":["image/png","image/jpeg","application/pdf","text/plain"]}
```

MIME types are checked against detected content, not the submitted filename. Size limits can be set
up to 50 MiB. Setting `protected:false` deliberately makes that field's downloads public independently
of collection read rules. Uploaded bytes live in `<GB_DATA_DIR>/uploads`, included in full data snapshots.
External database deployments still need persistent local upload storage; multi-instance file sharing
is not implemented. File-field renames update metadata; changing them to another column type is rejected.

## Collection schema and API tools

Dashboard → collection → columns now supports renaming collections, removing or
renaming columns, nullable/required fields, unique constraints, safe SQL defaults,
ordinary multi-column btree indexes, and structured unique/foreign-key/check
constraints. The generated integer primary key is immutable. Constraint replacement
is transactional: invalid existing data leaves the old constraint intact. Foreign
keys support NO ACTION, RESTRICT, CASCADE, SET NULL, and SET DEFAULT actions.
CHECK editing accepts one column compared with a literal using =, <>, <, <=, >,
>=, IS NULL, or IS NOT NULL; arbitrary SQL/exclusion constraints are not accepted.
A default is a SQL literal (e.g. `'draft'`, `0`, `true`, `'{}'::jsonb), `now()`,
`CURRENT_TIMESTAMP`, `CURRENT_DATE`, or `gen_random_uuid()`. Clear it to remove.
Record forms distinguish explicit NULL, empty string, and omitted/default values.

Admin endpoints:

- `PATCH /tables/{name}`: `{ "name": "new_name" }`.
- `PATCH /tables/{name}/columns/{column}`: optional name, type, required, unique,
  default (SQL expression string), or `drop_default: true`.
- `DELETE /tables/{name}/columns/{column}`; ownership/identity columns must first
  be released from their access/auth rules. Generated id cannot be removed.
- `GET/POST /tables/{name}/indexes`, `DELETE /tables/{name}/indexes/{name}`.
  Creation accepts name, columns, unique; constraint indexes are managed through
  constraints instead.
- `GET/POST /tables/{name}/constraints`, `PUT/DELETE /tables/{name}/constraints/{name}`.
  Unique: `{ "name":"unique_email", "kind":"unique", "columns":["email"] }`.
  Foreign key: kind `foreign_key`, columns, reference_table, reference_columns,
  optional on_delete/on_update. Check: kind `check`,
  `"check": {"column":"price","operator":">=","value":0}`.
- `GET /tables/schema`, `POST /tables/schema/diff` (target schema body),
  `POST /tables/schema/apply` with schema, current_hash from diff, and optional
  allow_destructive. The complete schema is authoritative: omitted collections
  and columns are removed only with destructive permission. No rename inference.
  Apply uses one transaction and rejects a stale current_hash. Back up before
  applying. Unknown SQL checks/advanced indexes are exported with warnings and
  block apply rather than being silently rewritten. App auth identity changes
  must use the auth API before exporting. Records, users, secrets and file bytes
  are not in a schema export; use full backup for recovery.

Field permissions are further restrictions on collection access, configured in the
column editor or `PUT /tables/{name}/fields/{column}` with read/write values
`inherit`, `public`, `authenticated`, `owner`, or `admin`; GET the `/fields` endpoint
to list. Owner rules require owner_column. Read rules remove inaccessible fields
from single/list/bulk responses. Filtering and sorting inaccessible fields are
rejected; full-text search excludes them. Owner-field query/write access requires
a collection owner rule on the same owner column. File access respects field
permissions even when the file itself is marked public. Admins retain schema and
record access. Password hashes are always protected.

`POST /api/{collection}/bulk` accepts an operation (`create`, `read`, `update`,
`delete`) and 1–100 items. Create items contain values; read/delete items contain
id; update items contain both. A batch uses one operation and one transaction:
validation, access, ownership, or constraint failures roll back the entire batch.
The response is `{operation,count,items}` (records for read, IDs otherwise). The
same collection operation rules apply; deletion also cleans associated files.
Request body limit remains 1 MiB and bulk database work has a 10-second deadline.

Rate limiting uses the connecting peer IP, without trusting forwarded headers:
`GB_API_RATE_LIMIT=300`, `GB_AUTH_RATE_LIMIT=30`, and
`GB_RATE_LIMIT_WINDOW_SECONDS=60`. A zero count disables that limiter. API limits
cover `/api/*`; the separate auth budget covers login/registration/recovery
requests. Health checks remain exempt. 429 responses include Retry-After seconds.
These limits are per process; a multi-instance deployment needs shared limits at
its ingress. Reverse proxies should apply per-client limits themselves.

## Operations and extensions

Database pooling is bounded by `GB_DB_MAX_OPEN` (20, minimum 2),
`GB_DB_MAX_IDLE` (5), `GB_DB_LIFETIME` (30m), and `GB_DB_IDLE_TIME` (5m).
Restart after changing these environment values. Connections have bounded startup
probes. `/admin/health` reports database connectivity and live pool statistics;
the dashboard health indicator refreshes every 30 seconds.

The dashboard now has Files (central searchable/paginated metadata browser,
download, delete and matching storage totals), Settings (project name, maintenance
mode and extension configuration), and Logs (latest retained errors). Uploads
remain associated with collection records. Admin APIs are `/admin/files`,
`DELETE /admin/files/{file-id}`, `GET/PUT /admin/settings`, `GET /admin/health`, and
`GET /admin/logs`; all require the dashboard admin session. Maintenance mode blocks
non-admin app data routes, while authentication, health and admin access remain
available. Settings persist in Postgres and are included in full backups.

App login now returns `refresh_token` and `refresh_expires_at` in addition to the
access token. `POST /api/auth/refresh` accepts `{"refresh_token":"..."}` and returns
a new access/refresh pair. Store the replacement atomically and serialize refresh
requests in your client: each refresh token can be used once. Replaying a consumed
token revokes its entire session, including its replacement tokens. Only SHA-256
hashes of refresh tokens are stored. Logout, session revocation, user disablement,
password recovery, and key rotation also prevent refreshing affected sessions.
`POST /api/auth/logout-all` revokes all sessions for the bearer-token user.
`GB_REFRESH_TTL` defaults to 720h (absolute lifetime, not sliding). Access tokens
keep their configured session TTL; refresh does not extend the original refresh
expiry. Existing clients can continue using access tokens without refresh.

Server application/request logs use JSON and persist to `data/logs/server.jsonl`,
rotated at approximately 2 MiB with one previous file. Dashboard logs show up to
200 retained ERROR entries. Bodies, authorization headers and query strings are
not logged. Embedded PostgreSQL diagnostics still appear separately in the CLI's
process log. Startup failures before logger initialization go to stderr.

Supported custom builds import `pkg/backend` and `pkg/extensions` rather than
editing the stock server. See `examples/custom-server/main.go`:

```sh
go build -o cyan-server ./examples/custom-server
```

An extension implements `Name() string` and `Register(*extensions.App) error` and
calls `extensions.Register` before `backend.Run`. `app.Handle(method,path,access,
handler)` mounts under `/api/custom/<extension-name>`. Explicit access values are
`extensions.Public`, `extensions.Authenticated`, or `extensions.Admin`; empty
access defaults to admin. `extensions.UserID(r.Context())` identifies an app user
on authenticated routes. `app.DB` exposes the shared pool and `app.Config()` reads
current extension JSON. The extension owns its business validation and row-level
checks. Do not put secrets in dashboard-visible extension configuration.

Extensions are disabled until enabled in Settings, for example:

```json
{"greeting":{"enabled":true,"config":{"message":"Hello"}}}
```

Configuration/enabled changes apply on the next request. Adding Go code requires
rebuilding a custom server. This is a compile-time extension interface, not a
runtime loader for arbitrary Go files or a sandbox. Custom releases must retain
compatible setup binaries; keep your custom build source under version control
and use `--binary-dir` when upgrading it so a stock release does not replace it.
