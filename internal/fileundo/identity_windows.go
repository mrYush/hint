package fileundo

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

func fileID(f *os.File, _ os.FileInfo) (string, error) {
	var id windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &id); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x:%x:%x", id.VolumeSerialNumber, id.FileIndexHigh, id.FileIndexLow), nil
}
