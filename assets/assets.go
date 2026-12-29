// Package assets embeds the built-in templates.
package assets

import (
	"embed"
	"io/fs"
)

//go:embed all:templates
var templates embed.FS

// UserConfig is the default ~/.config/wp/config.yaml written by
// `wp config init`.
//
//go:embed config.yaml
var UserConfig []byte

// Templates returns the built-in templates, one directory per template.
// "_workspace" is the skeleton rendered by `wp init`.
func Templates() fs.FS {
	sub, err := fs.Sub(templates, "templates")
	if err != nil {
		panic(err)
	}
	return sub
}
