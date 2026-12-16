//go:build darwin && !ios

package sandbox

import (
	"fmt"
	"os"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

const safeOpenFlags = unix.O_NONBLOCK | unix.O_NOFOLLOW
const pcCaseSensitive = 11

func volumeCaseInsensitive(path string) (bool, error) {
	value, err := unix.Pathconf(path, pcCaseSensitive)
	return value == 0, err
}

func identity(f *os.File) (string, uint64, bool, error) {
	var st unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &st); err != nil {
		return "", 0, false, err
	}
	var path [unix.PathMax]byte
	// F_GETPATH writes a path buffer rather than a lock structure.
	if err := unix.FcntlFlock(f.Fd(), unix.F_GETPATH, (*unix.Flock_t)(unsafe.Pointer(&path[0]))); err != nil {
		return "", 0, false, fmt.Errorf("get file path: %w", err)
	}
	return unix.ByteSliceToString(path[:]), uint64(st.Dev), st.Nlink == 1, nil
}

func swapNames(fd uintptr, a, b string) error {
	return unix.RenameatxNp(int(fd), a, int(fd), b, unix.RENAME_SWAP)
}

func setFileModTime(f *os.File, modified time.Time) error {
	ts, err := unix.TimeToTimespec(modified)
	if err != nil {
		return err
	}
	// The descriptor form preserves nanoseconds and addresses only the open stage.
	attrs := unix.Attrlist{Bitmapcount: unix.ATTR_BIT_MAP_COUNT, Commonattr: unix.ATTR_CMN_MODTIME}
	_, _, errno := unix.Syscall6(unix.SYS_FSETATTRLIST, f.Fd(), uintptr(unsafe.Pointer(&attrs)),
		uintptr(unsafe.Pointer(&ts)), unsafe.Sizeof(ts), 0, 0)
	if errno != 0 {
		return errno
	}
	return nil
}
