package workspacefs

import (
	"io/fs"
	"os"
	"strings"

	"golang.org/x/sys/windows"
)

const safeOpenFlags = 0

func volumeCaseInsensitive(string) (bool, error) { return false, nil }

func inode(os.FileInfo) uint64 { return 0 }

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

func diskSpace(path string, r *Reply) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	var available, total, free uint64
	if err = windows.GetDiskFreeSpaceEx(p, &available, &total, &free); err != nil {
		return err
	}
	const blockSize = 4096
	r.BlockSize = blockSize
	r.Blocks = total / blockSize
	r.Free = free / blockSize
	r.Available = available / blockSize
	return nil
}
