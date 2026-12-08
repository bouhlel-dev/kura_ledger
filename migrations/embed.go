// Package migrations embeds Kura's SQL migrations so the API and worker can
// apply them at startup without shipping loose files. The same .sql files are
// usable directly with psql for local exploration.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
