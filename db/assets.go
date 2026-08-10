// Package dbassets embeds the SQL migrations and seed data into the binary
// so cmd/server and cmd/setup have no runtime dependency on the source tree
// (needed for a single distributable binary).
package dbassets

import "embed"

//go:embed migrations/*.sql
var MigrationsFS embed.FS

//go:embed seed/seed.sql
var SeedFS embed.FS
