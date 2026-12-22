// Package resources holds the application's views.
package resources

import (
	"embed"
	"io/fs"
)

//go:embed views
var files embed.FS

// Views are the templates by the names the framework gives them.
var Views, _ = fs.Sub(files, "views")
