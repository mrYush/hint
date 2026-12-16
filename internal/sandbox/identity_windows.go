package sandbox

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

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
		return "", 0, false, errExcluded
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

// Query metadata without requesting access to the file contents.
func (t *tree) verifyRecoveryFile(rel string) error {
	path := filepath.Join(t.canonical, rel)
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(name, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(h), path)
	actual, volume, single, err := identity(f)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if !single || actual != path || volume != t.volume {
		return errExcluded
	}
	return nil
}

// Windows does not provide an exchange on two names relative to a pinned directory.
func swapNames(_ uintptr, _, _ string) error {
	return errors.ErrUnsupported
}

func setFileModTime(f *os.File, modified time.Time) error {
	stamp := windows.NsecToFiletime(modified.UnixNano())
	return windows.SetFileTime(windows.Handle(f.Fd()), nil, nil, &stamp)
}
