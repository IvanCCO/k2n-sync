//go:build !windows

package tray

import _ "embed"

//go:embed icon.png
var icon []byte

// templateIcon is the monochrome icon macOS tints for light and dark menu
// bars; other systems use icon.
//
//go:embed template.png
var templateIcon []byte
