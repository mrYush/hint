package workspacefs

import (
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
	_, _, errno := unix.Syscall(unix.SYS_FCNTL, f.Fd(), unix.F_GETPATH, uintptr(unsafe.Pointer(&path[0])))
	if errno != 0 {
		return "", 0, false, errno
	}
	return unix.ByteSliceToString(path[:]), uint64(st.Dev), st.Nlink == 1, nil
}
