// Package migrations carries the schema files so they travel with the binary.
package migrations

import "embed"

// FS holds every .sql migration, in name order.
//
//go:embed *.sql
var FS embed.FS
