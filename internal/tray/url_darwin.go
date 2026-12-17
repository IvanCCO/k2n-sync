//go:build darwin && cgo

package tray

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa
void k2nListenForURLs(void);
*/
import "C"

import "sync/atomic"

var urlOpened atomic.Pointer[func()]

//export k2nURLOpened
func k2nURLOpened() {
	if f := urlOpened.Load(); f != nil {
		go (*f)()
	}
}

// listenForURLs runs f when a k2n-sync:// link reaches the running app.
// macOS sends it as an Apple Event, not as a new process.
func listenForURLs(f func()) {
	urlOpened.Store(&f)
	C.k2nListenForURLs()
}
