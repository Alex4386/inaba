// Package scripts holds install.sh, which inaba-server serves at /install.sh.
package scripts

import _ "embed"

//go:embed install.sh
var Install string
