package sandbox

import (
	"errors"
	"io/fs"
	"os"
	"strings"

	"golang.org/x/sys/windows"
)

const safeOpenFlags = 0

func volumeCaseInsensitive(string) (bool, error) { return false, nil }

func identity(f *os.File) (string, uint64, bool, error) {
	h := windows.Handle(f.Fd())
	var st windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &st); err != nil {
		return "", 0, false, err
	}
	if st.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return "", 0, false, fs.ErrPermission
	}
	path := make([]uint16, 512)
	for {
		n, err := windows.GetFinalPathNameByHandle(h, &path[0], uint32(len(path)), 0)
		if err != nil {
			return "", 0, false, err
		}
		if int(n) < len(path) {
			return strings.TrimPrefix(windows.UTF16ToString(path[:n]), `\\?\`), uint64(st.VolumeSerialNumber), st.NumberOfLinks == 1, nil
		}
		if n > 32768 {
			return "", 0, false, fs.ErrInvalid
		}
		path = make([]uint16, n+1)
	}
}

// Windows does not provide an exchange on two names relative to a pinned directory.
func swapNames(_ uintptr, _, _ string) error {
	return errors.ErrUnsupported
}
