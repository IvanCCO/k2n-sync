//go:build (darwin && cgo) || windows

package tray

func available() bool { return true }
