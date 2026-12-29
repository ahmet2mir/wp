// Package assets embeds the only file wp ships: the commented user
// configuration written by `wp config init`. wp embeds no template and no
// structure; examples live in the examples/ directory of the repository.
package assets

import _ "embed"

// UserConfig is the default ~/.config/wp/config.yaml written by
// `wp config init`: comments and examples only, nothing active.
//
//go:embed config.yaml
var UserConfig []byte
