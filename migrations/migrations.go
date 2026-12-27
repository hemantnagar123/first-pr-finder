// Package migrations holds the SQL files that build the database, in order.
package migrations

import "embed"

// Files contains every .sql file in this folder, built into the program.
//
//go:embed *.sql
var Files embed.FS
