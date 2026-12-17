package main

import (
	"context"
	"os"
	"os/exec"
	"os/user"
	"runtime"
	"syscall"
	"unsafe"
)

// On Windows access control comes from the DACL, not POSIX bits.
func private(info os.FileInfo) bool { return true }
func secure(name string) bool {
	u, err := user.Current()
	if err != nil {
		return false
	}
	return exec.Command("icacls.exe", name, "/inheritance:r", "/grant:r", "*"+u.Uid+":F").Run() == nil
}

// CREDENTIALW, wincred.h. The generic credential persists on this machine only.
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

func credential(_ context.Context, key, token string) string {
	lib := syscall.NewLazyDLL("advapi32.dll")
	target, _ := syscall.UTF16PtrFromString(key)
	if token != "" {
		data := []byte(token)
		c := winCredential{kind: 1, target: target, size: uint32(len(data)), blob: &data[0], persist: 2}
		ok, _, _ := lib.NewProc("CredWriteW").Call(uintptr(unsafe.Pointer(&c)), 0)
		runtime.KeepAlive(c)
		if ok == 0 {
			return ""
		}
		return token
	}
	var p *winCredential
	ok, _, _ := lib.NewProc("CredReadW").Call(uintptr(unsafe.Pointer(target)), 1, 0, uintptr(unsafe.Pointer(&p)))
	if ok == 0 {
		return ""
	}
	defer lib.NewProc("CredFree").Call(uintptr(unsafe.Pointer(p)))
	return string(unsafe.Slice(p.blob, p.size))
}

func removeCredential(_ context.Context, key string) {
	target, _ := syscall.UTF16PtrFromString(key)
	syscall.NewLazyDLL("advapi32.dll").NewProc("CredDeleteW").Call(uintptr(unsafe.Pointer(target)), 1, 0)
}
