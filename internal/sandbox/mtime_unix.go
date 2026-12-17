//go:build (darwin && !ios) || (linux && !android)

package sandbox

import (
	"os"
	"time"

	"golang.org/x/sys/unix"
)

type fileTime = time.Time

func modificationTime(i os.FileInfo) fileTime { return i.ModTime().UTC() }

func setFileModTime(f *os.File, modified fileTime) error {
	ts, err := unix.TimeToTimespec(modified)
	if err != nil {
		return err
	}
	return setFileTimespec(f, ts)
}
