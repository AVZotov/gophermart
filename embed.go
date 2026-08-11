package gophermart

import "embed"

// EmbedMigrations holds the goose SQL migration files embedded in the binary.
//
//go:embed migrations/*.sql
var EmbedMigrations embed.FS
