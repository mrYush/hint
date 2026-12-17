package sandbox

import (
	"cmp"
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"syscall"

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

// Keep the native 100 ns ticks across the full FILETIME range.
type fileTime = windows.Filetime

func modificationTime(i os.FileInfo) fileTime {
	return fileTime(i.Sys().(*syscall.Win32FileAttributeData).LastWriteTime)
}

func fileTimeTicks(t fileTime) uint64 {
	return uint64(t.HighDateTime)<<32 | uint64(t.LowDateTime)
}

func compareFileTime(a, b fileTime) int { return cmp.Compare(fileTimeTicks(a), fileTimeTicks(b)) }

const maxProbeTicks = 2 * 10000000 // Two seconds in FILETIME ticks.

func isTimeRangeError(err error) bool {
	return errors.Is(err, windows.ERROR_INVALID_TIME) || errors.Is(err, windows.ERROR_ARITHMETIC_OVERFLOW) || errors.Is(err, windows.ERROR_INVALID_PARAMETER)
}

func probeFileTime(t fileTime, direction, step int) fileTime {
	ticks := fileTimeTicks(t)
	if direction > 0 {
		ticks += min(uint64(math.MaxUint64)-ticks, uint64(step))
	} else {
		ticks -= min(ticks, uint64(step))
	}
	return fileTime{HighDateTime: uint32(ticks >> 32), LowDateTime: uint32(ticks & 0xffffffff)}
}

var reopenFile = windows.NewLazySystemDLL("kernel32.dll").NewProc("ReOpenFile")

func setFileModTime(f *os.File, modified fileTime) error {
	h := windows.Handle(f.Fd())
	err := windows.SetFileTime(h, nil, nil, &modified)
	if !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return err
	}
	// The verified read handle identifies the file even when an editor renames it.
	// Request only the extra right needed to stamp an existing file.
	handle, _, callErr := reopenFile.Call(uintptr(h), windows.FILE_WRITE_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, 0)
	if windows.Handle(handle) == windows.InvalidHandle {
		return callErr
	}
	writeAttrs := windows.Handle(handle)
	return errors.Join(windows.SetFileTime(writeAttrs, nil, nil, &modified), windows.CloseHandle(writeAttrs))
}
