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

For source development, run `go run ./cmd/setup`, then `go run ./cmd/server`. The server does not create
the first admin. For a separately running Vite dashboard, `npm run dev` proxies API requests to
`127.0.0.1:8080`; override `VITE_API_BASE` when using another API address. Production builds use the
same origin by default. A server compiled without dashboard assets returns a clear 503 at dashboard
routes; API routes remain available.

Dashboard build configuration follows the official [SvelteKit SPA guide](https://svelte.dev/docs/kit/single-page-apps).
