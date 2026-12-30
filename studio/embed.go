//go:build studio

package studio

import "embed"

// StudioFS holds the compiled Img Studio static assets under dist/.
//
//go:embed all:dist
var StudioFS embed.FS
