//go:build !studio

package studio

import "embed"

// StudioFS is empty in headless builds (without -tags studio).
var StudioFS embed.FS
