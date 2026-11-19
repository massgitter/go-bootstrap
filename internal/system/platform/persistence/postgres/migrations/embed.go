package migrations

import "embed"

// FS embeds all versioned SQL migrations in this directory.
//
//go:embed *.sql
var FS embed.FS
