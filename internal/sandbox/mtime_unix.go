//go:build (darwin && !ios) || (linux && !android)

package sandbox

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

type fileTime = time.Time

func modificationTime(i os.FileInfo) fileTime { return i.ModTime().UTC() }

func compareFileTime(a, b fileTime) int { return a.Compare(b) }

const maxProbeTicks = int(2 * time.Second)

func isTimeRangeError(err error) bool {
	return errors.Is(err, unix.ERANGE) || errors.Is(err, unix.EOVERFLOW) || errors.Is(err, unix.EINVAL)
}

func probeFileTime(t fileTime, direction, ticks int) fileTime {
	return t.Add(time.Duration(direction * ticks))
}

func setFileModTime(f *os.File, modified fileTime) error {
	ts, err := unix.TimeToTimespec(modified)
	if err != nil {
		return err
	}
	return setFileTimespec(f, ts)
}
