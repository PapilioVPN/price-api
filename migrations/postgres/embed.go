// Package postgres embeds the SQL migrations shipped with this release.
package postgres

import "embed"

// Files contains native Goose SQL migrations in version order.
//
//go:embed *.sql
var Files embed.FS
