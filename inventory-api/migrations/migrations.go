package migrations

import _ "embed"

//go:embed 001_inventory_state.sql
var Initial string
