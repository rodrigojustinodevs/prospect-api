// Package migrations embute os arquivos SQL do goose.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
