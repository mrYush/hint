package workspacefs

import (
	"fmt"
	"os"
	"syscall"
)

const safeOpenFlags = syscall.O_NONBLOCK | syscall.O_NOFOLLOW

func volumeCaseInsensitive(string) (bool, error) { return false, nil }

func inode(info os.FileInfo) uint64 {
	st, _ := info.Sys().(*syscall.Stat_t)
	if st == nil {
		return 0
	}
	return st.Ino
}

func identity(f *os.File) (name string, volume uint64, singleLink bool, err error) {
	var st syscall.Stat_t
	if err = syscall.Fstat(int(f.Fd()), &st); err != nil {
		return
	}
	name, err = os.Readlink(fmt.Sprintf("/proc/self/fd/%d", f.Fd()))
	return name, st.Dev, st.Nlink == 1, err
}
