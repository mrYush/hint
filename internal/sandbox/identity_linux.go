//go:build linux && !android

package sandbox

import (
	"errors"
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

var renameat2 = unix.Renameat2

func swapNames(fd uintptr, a, b string) error {
	err := renameat2(int(fd), a, int(fd), b, unix.RENAME_EXCHANGE)
	// Both names are distinct entries in one directory and the flag is fixed.
	// Linux filesystems can report EINVAL when they do not implement exchange.
	if errors.Is(err, unix.EINVAL) {
		return errors.Join(errors.ErrUnsupported, err)
	}
	return err
}

func setFileTimespec(f *os.File, ts unix.Timespec) error {
	times := []unix.Timespec{{Nsec: unix.UTIME_OMIT}, ts}
	return unix.UtimesNanoAt(unix.AT_FDCWD, fmt.Sprintf("/proc/self/fd/%d", f.Fd()), times, 0)
}
