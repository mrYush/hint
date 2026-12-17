package sandbox

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestMirrorWindowsFutureModificationTime(t *testing.T) {
	r := testRoot(t)
	put(t, r.Dir(), "source", "initial")
	f, err := os.OpenFile(filepath.Join(r.Dir(), "source"), os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Count 100 ns ticks since 1601 without converting the whole span to nanoseconds.
	epoch := time.Date(1601, 1, 1, 0, 0, 0, 0, time.UTC)
	future := time.Date(2300, 1, 1, 0, 0, 0, 0, time.UTC)
	ticks := uint64(future.Unix()-epoch.Unix()) * 10000000
	want := windows.Filetime{LowDateTime: uint32(ticks & 0xffffffff), HighDateTime: uint32(ticks >> 32)}
	err = windows.SetFileTime(windows.Handle(f.Fd()), nil, nil, &want)
	if err := errors.Join(err, f.Close()); err != nil {
		t.Fatal(err)
	}
	checkMirrorStoredTime(t, r, want)
}
