//go:build linux && !android

package sandbox

import (
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

const safeOpenFlags = syscall.O_NONBLOCK | syscall.O_NOFOLLOW

func volumeCaseInsensitive(string) (bool, error) { return false, nil }

func identity(f *os.File) (name string, volume uint64, singleLink bool, err error) {
	var st syscall.Stat_t
	if err = syscall.Fstat(int(f.Fd()), &st); err != nil {
		return
	}
	name, err = os.Readlink(fmt.Sprintf("/proc/self/fd/%d", f.Fd()))
	return name, st.Dev, st.Nlink == 1, err
}

func swapNames(fd uintptr, a, b string) error {
	return unix.Renameat2(int(fd), a, int(fd), b, unix.RENAME_EXCHANGE)
}
