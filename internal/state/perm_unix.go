//go:build linux || darwin

package state

import "os"

func private(info os.FileInfo) bool { return info.Mode().Perm()&0077 == 0 }

func secure(name string) bool { return os.Chmod(name, 0600) == nil }
