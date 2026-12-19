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
Use `node scripts/release.mjs --all` for five targets: macOS/Linux amd64/arm64 and Windows amd64.
Windows artifacts end with .exe, including their platform-specific asset names.

`dist/assets/` contains individually downloadable binaries named, for example,
`cyan-server_linux_amd64` and `cyan-setup_linux_amd64`, together with `SHA256SUMS`.
The CLI downloads these from this repository's GitHub releases and verifies hashes before installation.
The CLI npm package contains no backend binaries and has no backend build/prepack hook.
`cyan create backend` fetches only SHA256SUMS plus its matching server/setup executables;
installation is activated only after both checksums match. New creation and `cyan backend upgrade` resolve GitHub's latest stable release;
explicit --backend-version pins a target and resumed installations keep their locked version.
Existing installations run offline. --binary-dir still supports local builds.

Publish the backend release (including Windows assets) before publishing the new downloader CLI. Commit and
push backend changes, then push a new v* tag. The workflow builds every target and gates
publication on a native Windows setup/restart/shutdown check. Manual workflow runs only upload
artifacts. No release is published by running the local build script. Never replace an existing
version's assets with different binaries. npm publishing is independent and requires no Go checkout.

Windows supports x64; use x64 Node under emulation or WSL2 on ARM devices. The embedded PostgreSQL
18.3 Windows x64 archive is available from the upstream binary provider. Native Windows ARM is
not part of the current supported release matrix. Windows .exe files are used
throughout install, setup, start, doctor, secret rotation, upgrade, backup and restore.

The CLI generates GB_CONTROL_TOKEN per started process and stores it only in the private process
record. A loopback-only authenticated POST /_cyan/control/stop cancels the Go server context and
waits for PostgreSQL shutdown; the token is omitted from CLI start/status output. The endpoint is
disabled when the token is absent. Windows process ownership uses PowerShell Get-CimInstance;
no taskkill/forceful termination fallback is used. Startup failures that cannot reach the control
endpoint retain process tracking for diagnosis and a later stop attempt. macOS/Linux retain SIGTERM.
The CLI Windows CI builds the backend default branch; push backend changes before running that job.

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

## Backend v0.2.0 application features

Migrations `0007`–`0009` add role/membership policy matrices,
column validation rules, record audit history and a persistent job/event outbox.
The dashboard includes Roles & memberships, Automations, and Audit history.
Collection editors expose relationship creation, record pickers, file ID copying,
value rules and automatic blank/default behavior. Dashboard file uploads still
belong to an existing record's FILE field; copying an uploaded ID makes independent
metadata and bytes so deleting one record cannot remove another record's asset.

- `GET/PUT /tables/{name}/policies`: complete role/operation matrix. Modes:
  `none`, `all`, `owner`, `member`; owner/member need `column`. A configured matrix
  takes precedence over legacy collection rules. Missing grants deny access.
- `/admin/roles` and `/admin/memberships`: admin-managed role definitions and user
  assignments. Empty membership scope is global; nonempty scope matches a record's
  configured team/project column. Scoped assignments do not grant global access.
- `GET /api/auth/memberships`: the authenticated app user's own assignments.
- `GET /tables/{name}/relationships`: names for API `expand`. Forward names are FK
  column names; reverse names are `<child_table>_<fk_column>`. Composite FKs remain
  managed constraints but do not participate in expansion/nested helpers.
- Nested create/update accepts forward `{create:{...}}` and `{id,update:{...}}`
  values, plus reverse `$relations` create/update/delete batches. Nested-only PATCH
  is allowed. Every target collection is independently authorized. Writes roll back
  together. Limits: three nesting levels and 100 mutated records. Expansion limits:
  three levels, 100 records/relation, 500 expanded records; no unbounded child fetches.
- `PUT /tables/{name}/validations/{column}`: numeric min/max/exclusive bounds, text
  lengths, RE2 patterns and allowed values. Existing data is checked before saving.
  Rules run on generated single/bulk/nested writes and audit restoration, including
  values resolved from SQL defaults. Custom raw SQL must enforce business rules
  itself, or use database CHECK constraints. NULL remains allowed on nullable fields.
- `$defaults:["column"]` resets writable fields to SQL defaults. Ownership and
  membership columns remain protected from client reassignment.
- `pkg/hooks`: before hooks run inside the record transaction; after hooks run only
  after commit and must honor context deadlines. Use tx, not the global pool, for
  related transactional reads. Hooks cover generated record mutations, not arbitrary
  SQL or database-driven cascades. `examples/platform-server` demonstrates hooks
  and `pkg/jobs.Register`. `pkg/jobs.Enqueue(ctx, tx, integrationID, payload, runAt)`
  schedules a task atomically with a business operation.
- Audit SQL triggers record integer-ID table changes and enqueue event jobs in the
  same transaction, including cascades. Password/secret/token-like columns are
  redacted. `/admin/audit/{id}/restore` restores a selected before/after scalar
  snapshot through validation/hooks with an expected latest audit ID. It does not
  restore file bytes, redacted secrets, cascaded records or a previous schema.
  History follows collection renames using database relation identity; restoring into
  a dropped-and-recreated collection is rejected. File metadata deletion queues
  durable byte cleanup, including cascades and cleanup after restarts.
  History retention is currently operator-managed; full backups remain essential.
- `/admin/integrations` configures webhooks, SMTP email and registered Go tasks;
  events, repeat intervals (minimum 10 seconds), one-time next_run, and manual runs
  feed `/admin/jobs`. Workers use leases and SKIP LOCKED, retry five times, and
  deliver at least once. Consumers must deduplicate deliveries. Schedules resume
  after restarts without replaying every missed interval. Disable/delete definitions
  deliberately; deleting an integration deletes its queued jobs.
- Webhooks can sign `<unix_timestamp>.<raw_body>` with HMAC-SHA256 using a secret
  environment variable. Headers: `X-Cyan-Timestamp`, `X-Cyan-Signature` (`sha256=hex`)
  and stable `X-Cyan-Delivery`. Private network targets and redirects are blocked.
  `GB_INTEGRATIONS_ALLOW_PRIVATE=true` explicitly permits internal destinations;
  only trusted administrators should configure integrations. Secret values are
  never stored in integration config or returned by the dashboard.

Schema snapshots include collection policies, validation and role definitions.
They exclude user assignments, audit records, job state and secrets; full database
backups include these. Custom code must preserve its own invariants and use custom
builds on upgrade. These features do not constitute PostgreSQL RLS or a sandbox
for extensions, and do not replace shared upload storage for multiple instances.

Generated mutations use shared schema advisory locks; schema/policy/audit-restore
operations use exclusive locks. Independent writes can run concurrently. The
configured connection budget is split between transaction and metadata/auth pools
(minimum one connection each), preventing writers from starving their own metadata
queries. Health exposes both pools. Row locks protect nested mutations; bulk locks
are acquired in ID order. Deadlocks/serialization/lock-timeout conflicts return 409
with Retry-After: retry the whole transaction, not an individual nested operation.


## Backend v0.3.0 developer tools

Migration `0010_developer_tools.sql` adds password policies, redirect allowlists,
passwordless email action tokens and cron schedules. CLI 1.0.12 bundles this backend;
SDK 0.3.0 adds recursive filters, junction helpers and passwordless login.

### Many-to-many relationships and expansion

`POST /tables/junctions` (administrator) creates a junction atomically:

```json
{"name":"project_tags","left":"projects","right":"tags","left_column":"project_id","right_column":"tag_id"}
```

The table gets an integer ID, two required foreign keys with ON DELETE CASCADE,
a unique pair and a reverse lookup index. Collection permissions start admin-only.
Existing junctions with two single-column foreign keys and a unique pair are also
discovered. The helper requires integer-ID API collections and targets their unique `id`; composite foreign-key
expansion is still unsupported. Aliases are returned by `/tables/{name}/relationships`;
for this example the forward many-to-many alias is `project_tags_tag_id_via_project_id`.

```json
{"$relations":{"project_tags_tag_id_via_project_id":{"connect":[3,4],"disconnect":[5]}}}
```

Send this to `PATCH /api/projects/1`. Parent update permission, target read permission
and junction create/delete permission are all required. Every junction write runs
normal validation/hooks in the same transaction. Duplicate links conflict; they
are not silently ignored. Target IDs are record IDs. Custom junction fields with
required values/defaults must be handled through ordinary junction CRUD instead.
`expand=project_tags_tag_id_via_project_id` returns target records, independently
checking junction and target permissions and hidden linking fields. Existing depth,
record and query budgets apply. The dashboard schema editor creates junctions;
existing-record forms connect/disconnect records.

### Rich filters

`filter` accepts nested `$and` and `$or` arrays, ANDs ordinary fields and permits
multiple comparison operators on one field. Depth is capped at five, expression
nodes at 100, JSON at 16 KiB and IN lists at 100. All branches validate hidden fields
and use bound parameters; permission predicates remain outside the entire filter.
New operators: starts_with, ends_with and not_in.

```json
{"$and":[{"price":{"gte":10,"lte":100}},{"$or":[{"status":{"eq":"published"}},{"featured":{"eq":true}}]}]}
```

### SQL Editor and CSV

`POST /admin/sql`: `{ "sql":"SELECT now()", "allow_write":false }`. Administrator
only, read-only by default, one statement in a transaction, five-second statement
and two-second lock deadlines, 1,000 displayed rows and 5 MiB result cap. Writes
require explicit opt-in. Transaction-control statements and backslashes inside
quoted literals are rejected by the conservative statement scanner; this is not
a general SQL parser or security sandbox. SQL executes with configured database
privileges and bypasses generated API permissions and Go validation/hooks. Managed
audit/file-cleanup triggers are attached to eligible integer-ID public tables.
Use managed schema tools for changes that must also update Cyan metadata.

`POST /admin/collections/{collection}/csv` accepts CSV with a header, at most 1,000
records/5 MiB, atomically through generated validation and hooks. Remove id and FILE
columns. Blank text stays empty; blank numeric/date/UUID values omit the field;
\N means NULL, \D means use default, and double a leading backslash for literal text.
Import creates records; it does not upsert or preserve source IDs. Errors roll back
the entire import. `GET` on the same endpoint exports at most 10,000 records/10 MiB.
Default export prefixes formula-like text for spreadsheet safety; `?raw=true`
preserves values with the documented sentinel escaping. CSV exports contain no file
bytes. Dashboard collection controls expose both operations.

The dashboard API Explorer tests local /api/ routes as admin, anonymous or with an
application-user bearer token. It never persists tokens, rejects external URLs and
redirects, limits displayed responses to 1 MiB, and has a 15-second timeout. Requests
operate on live project data. API Preview links prefill method and path.

### Password policies, callbacks and passwordless login

Auth settings expose `password_policy` with min_length/max_length (8–72 bytes),
require_uppercase, require_lowercase, require_digit and require_symbol. Rules apply
to registration, password changes and resets; existing passwords remain valid.
`redirect_urls` holds up to 50 exact HTTPS callback URLs; HTTP is accepted only for
localhost/loopback development. Credentials, fragments and wildcards are rejected.
Reset/verification requests accept `redirect_to`; confirmation returns the approved
URL and the hosted action page provides a return link. Removing an approved URL
invalidates its outstanding completion flow.

`allow_passwordless` requires SMTP and at least one approved application callback.
`POST /api/auth/magic/request` takes email and redirect_to, returning the same 202
for eligible/ineligible accounts. Existing active accounts can sign in; when registration is enabled, a verified
new account is created only after confirmation. Email links deliver a random one-use token in the
approved callback's fragment, never session credentials. Only its hash is stored;
expiry is 15 minutes. Password changes and resets retire outstanding magic links. `POST /api/auth/magic/confirm` consumes the token, verifies the
email and returns a normal access/refresh session. Disabled auth/login/accounts are
rejected. The frontend callback must exchange the token, clear the fragment and
persist the session appropriately. Allow its origin in GB_ALLOWED_ORIGINS for browser
API calls as well. Existing rate limits and account email cooldowns
apply. SMTP delivery currently uses the bounded in-process auth email queue.

### Custom hooks and jobs

`pkg/hooks.Register` now also receives `read` events for generated list/get/bulk
reads. Read-before callbacks use a read-only transaction and may veto; read-after
callbacks run after successful commit. List events have ID 0 and After.items.
Create/update/delete, nested/junction writes, file references, CSV import and audit
restoration continue through the shared mutation path. Direct SQL and database
cascades do not run Go CRUD hooks; SQL audit/outbox triggers still capture changes.

`pkg/authhooks.Register(operation,before,after)` supports signup, signin (password
or magic), signout, signout_all, refresh, password_change, password_reset,
email_verified, user_enabled, user_disabled and user_deleted. Empty operation matches
all. Before runs with the lifecycle transaction and can veto; after runs only after
commit. Events contain operation/user ID/email, never passwords or tokens. Use the
supplied transaction, honor context deadlines and enqueue durable jobs for external
side effects. Authentication hooks are application-user hooks, not dashboard-admin
hooks. See `examples/platform-server` for registration patterns.

Jobs remain durable and at least once. `GET /admin/job-handlers` lists registered
Go tasks in the running build; the dashboard offers these names. Register through
`pkg/jobs.Register` and enqueue with `pkg/jobs.Enqueue(ctx, tx, integrationID, payload,
runAt)`. New handlers require rebuilding the custom server. No runtime Go loader.

Integrations accept `cron_expression` and IANA `timezone` (default UTC). Five numeric
fields support *, ranges, lists and steps; Sunday is 0 or 7. Restricted day-of-month
and weekday use OR semantics. Cron and interval schedules are mutually exclusive.
Next occurrences are calculated in the configured timezone, using bundled zone data.
Nonexistent DST wall-clock times are skipped; repeated times can run twice. Schedule
advancement and job enqueue are transactional; missed intervals are coalesced after
restart. Cron has minute resolution, not seconds. The dashboard shows both fields.

## Backend v0.4 platform services

This source tree now accepts `select=id,name` on list/get requests. Selections
validate all fields and reject hidden/password fields, including empty results.
Projection is applied after relationship expansion and field sanitization; it
currently reduces response fields, not underlying SQL reads.

ID keyset pagination: `?cursor=start&envelope=true&perPage=20`, then pass the
returned nextCursor as cursor. Cursor mode only supports ascending integer ID
order, cannot combine with page, and reports counts for remaining matching rows.
Permissions and filters apply to every page. Cursors are positions, not credentials.

Passwordless registration now creates a verified account only after a valid email
link is confirmed, provided registration remains enabled. Pending tokens are hashed,
expire after 15 minutes, and honor the redirect allowlist and email cooldown. Disabled
existing accounts cannot use this path. Passwordless-only accounts can set a password
through recovery. Apply migration 0011 before running this source version.

`cyan create backend --wizard` prompts for directory, database mode/DSN, HTTP port,
public URL and CORS origins. Existing projects are preserved. DSNs are saved only
in the private .env file. Bootstrap administrator prompting follows the wizard.

Dockerfile, compose.yaml and deploy/ provide the external-PostgreSQL container path
and HTTPS reverse-proxy instructions. HTTP header/body-read/write deadlines are
10/60/60 seconds with a 1 MiB header limit; existing JSON/query/file-size limits
remain in force. Docker images and an actual HTTPS deployment have not yet been
verified. CLI 1.0.13 bundled v0.4.0; CLI 1.0.14 instead downloads the latest stable GitHub Release on demand (this source targets v0.4.1).

Full generated OpenAPI remains separate work.


### Primary keys, relationships and upserts

Manage the native PostgreSQL primary key in Manage Collection → Columns, or
`GET/PUT /tables/{name}/primary-key` with `{"columns":["tenant","code"]}`.
Integer, text and UUID fields, including composite keys, are supported. Existing
rows must satisfy uniqueness and NOT NULL; failures roll the change back, including
inbound foreign keys. Prior keys retain unique indexes to preserve references.
The generated integer `id` remains a protected, stable internal locator for existing
CRUD, file and audit APIs. This does not adopt arbitrary tables without that locator.

`POST /api/{collection}/by-key` takes `operation` (read/update/delete), exactly the
current primary-key fields in `key`, and `values` for updates. It follows generated
CRUD permissions, validation, hooks and audit history. Legacy /{id} paths still work.
Schema export/diff/apply includes explicit primary_key; a key change is destructive.

Composite foreign keys expand in both directions. Discover aliases with
`GET /tables/{name}/relationships`: the forward alias is the constraint name and
reverse is source_collection_constraint_name. Metadata includes columns/target_columns.
All key components are matched together; a NULL component yields no related record.
Each target uses its own read and field permissions. Existing depth/record limits
apply. Composite nested mutations are deliberately rejected; write each collection
through its normal endpoints.

`POST /api/{collection}/upsert` takes `on_conflict` (columns matching a complete
unique index or primary/unique constraint) and `values`. NULL/missing conflict values
are rejected; partial indexes are not supported. It returns `{id,created,message}`.
An advisory transaction lock serializes matching upserts and an existing row is
locked before update. Database uniqueness remains the final authority; concurrent
ordinary creates or SQL writes may still cause a 409 that callers should retry.
Both create AND update grants are required, and the resulting row must satisfy both
policies. It runs shared validation, ownership protection, hooks and audit atomically.

### Conditional access

Each role/operation policy supports a JSON `condition`, editable in Permissions.
Example: `{"$and":[{"status":{"eq":"published"}},{"author_id":{"eq":"$auth.id"}}]}`.
The filter grammar supports bounded AND/OR and the existing typed comparison operators;
no raw SQL or JavaScript expressions are executed. Conditions AND with the grant's
all/owner/member scope; matching role grants OR together. An update must satisfy its
policy before and after the write. Administrators retain full access.

Any condition containing `$auth.id` fails closed for anonymous requests, including
an OR containing that placeholder. Use separate public/authenticated grants when a
public branch is needed. Hidden-field response rules still apply. Column rename
rewrites filter field references, and dropping a referenced column is blocked until
the condition is removed. Invalid conditions are rejected when saved/imported.

### Buckets, S3 and signed links

Storage Buckets in the dashboard manages independent buckets, uploads, downloads,
public visibility, deletion and signed-link copying. These objects are separate
from record-associated FILE fields, which retain their existing local storage path.

Admin routes: GET/POST `/admin/storage/buckets`, PATCH/DELETE
`/admin/storage/buckets/{bucket}`. Create uses id, provider (`local` or `s3`), public,
max_bytes (up to 50 MiB), and mime_types. Provider is immutable; physical S3 buckets
must already exist. Logical buckets share one configured physical S3 bucket.

App routes:
- GET/POST `/api/storage/v1/buckets/{bucket}/objects` (50 per list page).
- GET/DELETE `/api/storage/v1/objects/{object}`.
- POST `/api/storage/v1/objects/{object}/sign` with `expires_in` from 1 to 900 seconds.

Authenticated users upload and own their objects; only owners/admins list, delete
or sign them. Public buckets allow anonymous downloads, not anonymous listing or
uploads. Private downloads require bearer authentication or a signed link.
Signed links proxy through Cyan for both local and S3 storage; they are not direct
S3 presigned URLs. Treat them as bearer credentials. Deletion revokes them immediately;
JWT-secret rotation also invalidates all outstanding links. Physical deletion retries
in the background. Reserved upload keys let crash cleanup reclaim orphaned bytes.

Local objects live under the configured uploads directory's buckets/ subdirectory
and are included by recursive file backups. S3 metadata is in PostgreSQL, but remote
S3 bytes are NOT copied into CLI backups: enable independent object backups/versioning
and restore matching metadata and objects. Keep the physical S3 bucket private.

Configure the server environment (never frontend variables):
- GB_S3_BUCKET, GB_S3_REGION (default us-east-1).
- GB_S3_ENDPOINT for compatible providers; HTTPS required.
- GB_S3_ACCESS_KEY and GB_S3_SECRET_KEY, optional GB_S3_SESSION_TOKEN;
  alternatively the standard AWS credential chain is used.
- GB_S3_PATH_STYLE defaults true; set false for virtual-host addressing.
- GB_S3_ALLOW_INSECURE=true is only for explicit local HTTP test endpoints.

The official AWS Go SDK signs requests. Permissions needed are object Put/Get/Delete
on the configured bucket's cyan/ prefix. Changing the physical bucket/endpoint after
uploads requires separately moving objects; it is not an automatic migration.

### Google and GitHub OAuth

Set GB_PUBLIC_URL to the public backend origin, and configure either or both:
GB_OAUTH_GOOGLE_CLIENT_ID / GB_OAUTH_GOOGLE_CLIENT_SECRET and
GB_OAUTH_GITHUB_CLIENT_ID / GB_OAUTH_GITHUB_CLIENT_SECRET. Restart the server after
environment changes. Register these exact provider callbacks:
`{GB_PUBLIC_URL}/api/auth/oauth/google/callback` and
`{GB_PUBLIC_URL}/api/auth/oauth/github/callback`.
Enable application auth/login and approve the frontend's exact redirect URL in
Sign-in Settings. Registration must also be enabled for new provider accounts.
`GET /api/auth/providers` lists configured providers, never credentials.

The SDK's prepareOAuth creates a frontend PKCE verifier; keep it in sessionStorage
per browser tab, navigate to its URL, then exchange the fragment's `token` with
exchangeOAuth and clear the fragment. The backend adds its own provider PKCE,
hash-only expiring state, an HttpOnly browser-binding cookie, and a 90-second one-use
handoff. Session tokens never appear in redirect URLs. Only verified provider email
addresses are accepted. Provider tokens are not persisted or exposed.

Identities bind to provider + subject. Email collisions with an existing account
are rejected rather than linked automatically. Explicit account linking is not
implemented. Disabled users and removed redirect destinations are rejected. Google
and GitHub protocol checks use mocked providers; an actual provider login requires
registered credentials and has not been exercised in this development environment.

### Realtime

`GET /api/{collection}/realtime` is an authenticated/permission-checked SSE stream
(optional stable integer id query). Events are create, update, delete and resync.
The SDK subscribe helper sends bearer headers, refreshes sessions on reconnect and
returns an unsubscribe function. Use resync to refetch the authorized collection;
fetch the initial snapshot after subscribing, and merge/deduplicate by stable id.

PostgreSQL NOTIFY is emitted only after audited writes commit, including writes
from other Cyan instances. Each event rechecks the current session, policies and
field restrictions. Leaving a visible scope produces delete; new/update payloads
contain current authorized state, never raw historical audit rows. There is no
presence, broadcast, durable replay or delivery guarantee. Initial connection,
reconnection, queue overflow and 15-second permission refresh emit resync. Clients
must refetch on these signals to recover missed changes or membership revocations.
The server caps subscriptions at 256 per instance and queued events at 32 per
subscriber. A dedicated listener uses one extra PostgreSQL connection beyond the
configured SQL pools. Reverse proxies must disable buffering and permit long-lived
SSE responses. S3 transfers and ordinary HTTP requests retain bounded deadlines.

Verification: Go package checks, 13 SDK tests and type checks, dashboard checks/build,
disposable PostgreSQL migrations and API checks (scripts/services-smoke.mjs), and
mocked provider OAuth roundtrips. The smoke script requires explicit
CYAN_PLATFORM_TEST_CONFIG (private environment JSON) and optional
CYAN_PLATFORM_TEST_URL; use only disposable data with SMTP captured in
GB_DATA_DIR/mail.json and a mock S3 service. It creates test users/collections/objects.
Docker's daemon was unavailable, and real S3 credentials/providers were not tested.


## Project extensions API v1 (v0.5.0)

The setup executable reports `extensionsApi: 1` in `--runtime-info`. CLI 1.1.0
compiles project JS/TS into `.harbour/extensions/manifest.json` and hashed IIFE
bundles. The server verifies API version, hashes and entry definitions before
activating a generation. SDK 0.5.0 exports the typed server definition helpers.
Release the backend before publishing the dependent CLI and project templates.

Routes are mounted below `/api/custom/project/`; the `project` Go extension name
is reserved. Loopback reload control requires the per-instance control secret.
The normal maintenance, CORS and rate-limit middleware still applies. Requests
pin one generation, and a failed reload keeps the previous generation active.
Before hooks reuse the original database transaction; after hooks run after
commit. A minimum metadata pool capacity is enforced for shared transactions.

Limits: 128 entrypoints, 2 MiB per bundle, 256 VM stack frames, five seconds per
invocation, eight nested script calls. Each invocation gets a fresh Goja VM;
there is no persistent global state, Node environment or outbound fetch API.
These bounds do not provide hard heap isolation: only trusted project authors
should write scripts. Back up project source separately from database snapshots.

Focused checks: `go test ./internal/projectscripts ./internal/handlers
./internal/projectauth ./internal/server ./pkg/hooks ./pkg/authhooks ./pkg/jobs`,
SDK `npm test`, CLI `node --test tests/extensions.test.js`.

## Automatic releases and CLI compatibility

Merges to main build the dashboard and runtime binaries, verify checksums,
run the Windows native runtime check, and exercise install and upgrade with
the npm CLI declared by the setup binary's `minimumCliVersion`. GitHub publishes
the next patch tag for the tested commit. Explicit version tags still work.
Backend releases include `compatibility.json`, and the CLI also checks the
minimum from the verified setup binary before activating an upgrade.

CLI versions released before compatibility checks still follow GitHub's latest
stable release. The workflow publishes a prerelease if the minimum rises
above the legacy 1.1.0 baseline. Review the distribution plan before promoting
such a release to latest.

Legacy collection authentication endpoints and token validation have been
retired. App users use project-wide authentication. Legacy database tables and
metadata are retained, and schema exports still preserve old identity metadata.
