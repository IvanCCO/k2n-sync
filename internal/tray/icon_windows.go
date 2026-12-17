package tray

import _ "embed"

// Windows wants an ICO.
//
//go:embed icon.ico
var icon []byte

//go:embed template.png
var templateIcon []byte
