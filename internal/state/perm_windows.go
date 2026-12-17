package state

import (
	"os"
	"os/exec"
	"os/user"
)

// private trusts the DACL: on Windows access control does not come from
// POSIX bits.
func private(os.FileInfo) bool { return true }

// secure limits the file's ACL to the current user.
func secure(name string) bool {
	u, err := user.Current()
	if err != nil {
		return false
	}
	return exec.Command("icacls.exe", name, "/inheritance:r", "/grant:r", "*"+u.Uid+":F").Run() == nil
}
