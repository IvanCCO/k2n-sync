package keychain

import (
	"context"
	"runtime"
	"syscall"
	"unsafe"
)

// winCredential is CREDENTIALW from wincred.h. The generic credential
// persists on this machine only.
type winCredential struct {
	flags, kind     uint32
	target, comment *uint16
	written         syscall.Filetime
	size            uint32
	blob            *byte
	persist, count  uint32
	attributes      uintptr
	alias, user     *uint16
}

var advapi32 = syscall.NewLazyDLL("advapi32.dll")

// Read returns the secret stored under key, or "" if there is none.
func Read(_ context.Context, key string) string {
	target, _ := syscall.UTF16PtrFromString(key)
	var p *winCredential
	ok, _, _ := advapi32.NewProc("CredReadW").Call(uintptr(unsafe.Pointer(target)), 1, 0, uintptr(unsafe.Pointer(&p)))
	if ok == 0 {
		return ""
	}
	defer advapi32.NewProc("CredFree").Call(uintptr(unsafe.Pointer(p)))
	return string(unsafe.Slice(p.blob, p.size))
}

// Write stores secret under key and reports whether the system accepted it.
func Write(_ context.Context, key, secret string) bool {
	target, _ := syscall.UTF16PtrFromString(key)
	data := []byte(secret)
	c := winCredential{kind: 1, target: target, size: uint32(len(data)), blob: &data[0], persist: 2}
	ok, _, _ := advapi32.NewProc("CredWriteW").Call(uintptr(unsafe.Pointer(&c)), 0)
	runtime.KeepAlive(c)
	return ok != 0
}

// Delete removes the secret stored under key, if any.
func Delete(_ context.Context, key string) {
	target, _ := syscall.UTF16PtrFromString(key)
	advapi32.NewProc("CredDeleteW").Call(uintptr(unsafe.Pointer(target)), 1, 0)
}
