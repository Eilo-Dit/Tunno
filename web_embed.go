package tunno

import (
	"embed"
	"io/fs"
)

//go:embed all:web/dist
var embeddedWebFS embed.FS

// WebDistFS returns the embedded frontend filesystem rooted at web/dist.
func WebDistFS() (fs.FS, error) {
	return fs.Sub(embeddedWebFS, "web/dist")
}
