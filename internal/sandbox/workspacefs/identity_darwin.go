package workspacefs

import (
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/unix"
)

const safeOpenFlags = unix.O_NONBLOCK | unix.O_NOFOLLOW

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
