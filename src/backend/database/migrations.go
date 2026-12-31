// Package database embeds the reviewed SQL migrations without rewriting them.
package database

import "embed"

//go:embed migrations/*.sql
var FS embed.FS
