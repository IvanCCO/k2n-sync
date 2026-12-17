//go:build !(darwin && cgo)

package tray

// listenForURLs does nothing: elsewhere a link starts a new process, which
// hands over to the running copy.
func listenForURLs(func()) {}
