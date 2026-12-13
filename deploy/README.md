# Docker and HTTPS deployment

Create a private environment file (never commit it):

```
CYAN_DATABASE_PASSWORD=replace-with-a-random-password
CYAN_DATABASE_DSN=postgres://cyan:replace-with-a-random-password@database:5432/cyan?sslmode=disable
CYAN_PUBLIC_URL=https://api.example.com
CYAN_ALLOWED_ORIGINS=https://app.example.com
```

URL-encode special characters in the DSN password. The database hostname is
`database` inside Compose. Its port is not published to the host.

```
docker compose --env-file /private/path/cyan.env build
docker compose --env-file /private/path/cyan.env run --rm --entrypoint cyan-setup backend
docker compose --env-file /private/path/cyan.env up -d
```

Setup prompts for the initial administrator. Alternatively supply GB_ADMIN_EMAIL
and GB_ADMIN_PASSWORD to the setup container through a private environment file;
remove bootstrap credentials afterward. Persistent database data and backend
uploads/signing credentials live in separate named volumes. Never use `down -v`
for an upgrade. Back up both volumes and verify recovery before upgrading.

Run Caddy on the host with CYAN_DOMAIN=api.example.com and deploy/Caddyfile.
Point DNS at the host, allow inbound TCP 80/443 and let Caddy provision certificates.
Keep backend port 8080 bound to loopback. Set GB_PUBLIC_URL and approved auth
callbacks to their public HTTPS URLs; CORS origins are a separate allowlist.
Apply per-client rate limits at ingress: Cyan deliberately does not trust arbitrary
forwarded IP headers. Allow the proxy request size to accommodate configured file
limits; use suitable proxy read/write timeouts for your workload.

The Docker path uses external PostgreSQL rather than downloading an embedded copy.
Cyan's external-database upgrade backup requirements still apply. Image changes are
not database rollbacks; never downgrade executables against migrated data.

For SSE realtime, leave proxy buffering disabled (the sample uses immediate flushes)
and allow long-lived connections. A resync event tells clients to refetch.

OAuth and S3 variables must reach the container, not only Compose interpolation.
Use a private Compose override adding an env_file to backend (or explicit environment
entries). Never bake credentials into the image. See RELEASING.md for GB_OAUTH_* and
GB_S3_* names. Provision the physical S3 bucket separately, keep it private, and
back it up independently: the database volume contains metadata, not remote bytes.
