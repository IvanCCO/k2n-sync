//go:build !((darwin && cgo) || linux || windows)

package tray

// Run runs work: this build has no system tray (macOS builds without cgo).
// The local panel stays available.
func Run(_ Menu, work func(*Tray)) { work(nil) }
