//go:build (darwin && !ios) || windows || (linux && !android)

package sandbox

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// Copy to a fresh file under a pinned parent. A new file must never replace a
// concurrently created name. Keep the displaced file until publication succeeds.
func transfer(from, to *tree, rel string, want, old version) (published version, err error) {
	if err = to.allowed(rel); err != nil {
		return published, err
	}
	if want.Kind == 'f' && want.sameContents(old) {
		if err = from.copyVersion(rel, want, io.Discard); err != nil {
			return published, err
		}
		return to.updateModTime(rel, want, old)
	}
	parent, err := to.parent(rel)
	if err != nil {
		return published, err
	}
	defer func() { err = errors.Join(err, parent.Close()) }()
	name := filepath.Base(rel)
	if want.Kind == 'd' {
		if old.Kind != 0 {
			return published, conflict(rel)
		}
		return want, parent.Mkdir(name, 0700)
	}
	if old.Kind == 'd' {
		return published, conflict(rel)
	}
	stage := ".hint-transfer-" + rand.Text()
	createMode := fs.FileMode(0600)
	if want.Exec {
		createMode = 0700
	}
	var oldPerm fs.FileMode
	if old.Kind == 'f' {
		i, e := parent.Lstat(name)
		if e != nil {
			return published, e
		}
		if !i.Mode().IsRegular() {
			return published, conflict(rel)
		}
		oldPerm = i.Mode().Perm()
	}
	dst, err := parent.OpenFile(stage, os.O_WRONLY|os.O_CREATE|os.O_EXCL, createMode)
	if err != nil {
		return published, err
	}
	defer func() { err = errors.Join(err, parent.Remove(stage)) }()
	err = from.copyVersion(rel, want, dst)
	if err == nil && old.Kind == 'f' {
		// Apply the destination mode after copying so umask only affects new files.
		perm := oldPerm
		if want.Exec != old.Exec {
			perm &^= 0111
			if want.Exec {
				perm |= 0100
			}
		}
		err = dst.Chmod(perm)
	}
	if err == nil {
		published = want
		published.Modified, err = stampFile(dst, want.Modified)
	}
	if err = errors.Join(err, dst.Close()); err != nil {
		return published, err
	}
	if old.Kind != 0 {
		return published, to.replace(parent, rel, stage, old, oldPerm)
	}
	if err = to.allowed(rel); err != nil {
		return published, err
	}
	if err = to.ctx.Err(); err != nil {
		return published, err
	}
	return published, parent.Link(stage, name)
}

// copyVersion discards a stale scan before publishing contents or a timestamp.
func (from *tree) copyVersion(rel string, want version, w io.Writer) error {
	got, _, err := from.inspect(rel, w)
	// A producer may rename a temporary file or change its permissions
	// after the scan. Retry only before copying, never on a staging error.
	if got.Kind == 0 && (onlyError(err, fs.ErrNotExist) || (from.private && onlyError(err, fs.ErrPermission))) {
		err = unstable(rel)
	}
	if err == nil && got != want {
		err = unstable(rel)
	}
	return err
}

// updateModTime keeps open writers attached to the destination inode.
func (t *tree) updateModTime(rel string, want, old version) (published version, err error) {
	f, info, err := t.open(rel, os.O_RDONLY, 0)
	if err != nil {
		return published, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	current, _, err := t.hashOpened(rel, f, info, io.Discard)
	if err != nil {
		return published, err
	}
	if current != old {
		return published, conflict(rel)
	}
	// Recheck the grant and destination after hashing, immediately before the write.
	before, err := t.checkHandle(f, rel)
	if err != nil {
		return published, err
	}
	if !sameFileState(info, before) {
		return published, conflict(rel)
	}
	if err = t.ctx.Err(); err != nil {
		return published, err
	}
	applied, err := writeModTime(f, want.Modified)
	if err != nil {
		return published, err
	}
	if before.Size() != applied.Size() || before.Mode() != applied.Mode() {
		return published, conflict(rel)
	}
	stored := modificationTime(applied)
	// A rounded result needs an independent check on the destination filesystem.
	// Use a disposable file so the range probe never retimes a live writer.
	if compareFileTime(stored, want.Modified) != 0 {
		var expected fileTime
		expected, err = t.probeModTime(rel, want.Modified, stored)
		if (err == nil || errors.Is(err, errTimeRange)) && compareFileTime(expected, stored) != 0 {
			return published, conflict(rel)
		}
	}
	if err == nil {
		var after os.FileInfo
		after, err = t.checkHandle(f, rel)
		if err == nil && !sameFileState(applied, after) {
			return published, conflict(rel)
		}
		if err == nil {
			err = t.ctx.Err()
		}
	}
	if err != nil {
		return published, errors.Join(err, restoreModTime(f, rel, before, applied, old))
	}
	want.Modified = stored
	return want, nil
}

// Undo our metadata change on the original handle unless an editor changed it again.
func restoreModTime(f *os.File, rel string, before, applied os.FileInfo, old version) error {
	now, err := f.Stat()
	if err != nil {
		return err
	}
	if !sameFileState(applied, now) {
		return conflict(rel)
	}
	// A same-size edit can retain the applied timestamp on a coarse filesystem.
	// Verify only the bytes of the original handle, even if its path has moved.
	digest, size, err := digestContents(io.NewSectionReader(f, 0, applied.Size()), io.Discard)
	if err != nil {
		return fmt.Errorf("verify contents before restoring modification time of %q: %w", rel, err)
	}
	if size != applied.Size() || digest != old.Digest {
		return conflict(rel)
	}
	now, err = f.Stat()
	if err != nil {
		return err
	}
	if !sameFileState(applied, now) {
		return conflict(rel)
	}
	restored, err := writeModTime(f, modificationTime(before))
	if err != nil {
		return fmt.Errorf("restore modification time of %q: %w", rel, err)
	}
	if !sameFileState(before, restored) {
		return conflict(rel)
	}
	return nil
}

func (t *tree) probeModTime(rel string, requested, observed fileTime) (fileTime, error) {
	for path := rel; ; path = filepath.Dir(path) {
		if err := t.allowed(rel); err != nil {
			return observed, err
		}
		parent, err := t.parent(path)
		if err != nil {
			return observed, err
		}
		stored, denied, err := probeInDirectory(parent, requested)
		closeErr := parent.Close()
		if !denied || closeErr != nil {
			return stored, errors.Join(err, closeErr)
		}
		// If we cannot create a sibling, a discrepancy larger than a filesystem
		// tick already establishes the range error without another write.
		if outsideRoundingWindow(observed, requested) {
			return observed, timeRangeError(observed, requested)
		}
		if filepath.Dir(path) == "." {
			return t.probeInTempDirectory(requested, err)
		}
	}
}

// A read-only project can share a volume with the core's temporary directory.
func (t *tree) probeInTempDirectory(requested fileTime, createErr error) (stored fileTime, err error) {
	dir, err := os.OpenRoot(os.TempDir())
	if err != nil {
		return stored, err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	f, err := dir.Open(".")
	if err != nil {
		return stored, err
	}
	_, volume, _, err := identity(f)
	if err = errors.Join(err, f.Close()); err != nil {
		return stored, err
	}
	if volume != t.volume {
		return stored, fmt.Errorf("temporary directory for the timestamp probe is on a different volume: %w", createErr)
	}
	stored, _, err = probeInDirectory(dir, requested)
	return stored, err
}

// Only a denied creation permits trying another directory.
func probeInDirectory(parent *os.Root, requested fileTime) (stored fileTime, denied bool, err error) {
	name := ".hint-transfer-" + rand.Text()
	probe, err := parent.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return stored, errors.Is(err, fs.ErrPermission), err
	}
	defer func() { err = errors.Join(err, probe.Close(), parent.Remove(name)) }()
	stored, err = stampFile(probe, requested)
	return stored, false, err
}

var errTimeRange = errors.New("modification time outside the destination filesystem range")

func outsideRoundingWindow(stored, requested fileTime) bool {
	direction := compareFileTime(requested, stored)
	return direction != 0 && compareFileTime(requested, probeFileTime(stored, direction, maxProbeTicks)) == direction
}

func timeRangeError(stored, requested fileTime) error {
	return fmt.Errorf("%w: requested %v, stored %v", errTimeRange, requested, stored)
}

// stampFile checks the precision and range on a disposable file before publication.
func stampFile(f *os.File, requested fileTime) (fileTime, error) {
	return stampAtPrecision(requested, func(ts fileTime) (fileTime, error) {
		info, err := writeModTime(f, ts)
		if err != nil {
			return ts, err
		}
		return modificationTime(info), nil
	})
}

func stampAtPrecision(requested fileTime, write func(fileTime) (fileTime, error)) (fileTime, error) {
	stored, err := write(requested)
	if err != nil || compareFileTime(stored, requested) == 0 {
		return stored, err
	}
	if err := checkTimeRange(stored, requested, write); err != nil {
		return stored, err
	}
	final, err := write(stored)
	if err == nil && compareFileTime(final, stored) != 0 {
		err = fmt.Errorf("destination did not retain the probed modification time %v", stored)
	}
	return stored, err
}

// A representable tick on the far side of the request confirms ordinary rounding.
// Start two seconds from the stored tick to span even FAT precision in one probe.
// A rejecting endpoint can fall inside this interval, so narrow it in native ticks.
func checkTimeRange(stored, requested fileTime, write func(fileTime) (fileTime, error)) error {
	if outsideRoundingWindow(stored, requested) {
		return timeRangeError(stored, requested)
	}
	direction := compareFileTime(requested, stored)
	low, high := 0, maxProbeTicks
	step := high
	for low < high {
		beyond, err := write(probeFileTime(stored, direction, step))
		switch {
		case err != nil:
			if !isTimeRangeError(err) {
				return fmt.Errorf("probe destination timestamp range: %w", err)
			}
			high = step - 1
		case compareFileTime(beyond, requested) != -direction:
			return nil
		default:
			low = step
		}
		step = low + (high-low+1)/2
	}
	return timeRangeError(stored, requested)
}

func writeModTime(f *os.File, modified fileTime) (os.FileInfo, error) {
	if err := setFileModTime(f, modified); err != nil {
		return nil, fmt.Errorf("set modification time: %w", err)
	}
	return f.Stat()
}

// Reserve a unique recovery name and verify hard link support before touching
// the original. The transfer name always belongs to the staged file.
func (t *tree) replace(parent *os.Root, rel, stage string, old version, oldPerm fs.FileMode) (err error) {
	name := filepath.Base(rel)
	backup := ".hint-recovery-" + rand.Text()
	saved := filepath.Join(filepath.Dir(rel), backup)
	staged, err := parent.Lstat(stage)
	if err != nil {
		return err
	}
	if err = parent.Link(stage, backup); err != nil {
		return err
	}
	keep := false
	defer func() {
		if keep {
			err = errors.Join(err, fmt.Errorf("recover the displaced file at %q", saved))
		} else {
			err = errors.Join(err, parent.Remove(backup))
		}
	}()
	dir, err := parent.Open(".")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	if err = t.allowed(rel); err != nil {
		return err
	}
	if err = t.ctx.Err(); err != nil {
		return err
	}
	// Prefer a continuous name on filesystems with native exchange. Windows
	// uses a checked move followed by a no-replace link under the same parent.
	err = swapNames(dir.Fd(), name, backup)
	exchanged := !errors.Is(err, errors.ErrUnsupported)
	if !exchanged {
		err = parent.Rename(name, backup)
	}
	if err != nil {
		return err
	}
	err = t.verifyDisplaced(parent, rel, saved, old, oldPerm)
	if err == nil && !exchanged {
		err = parent.Link(stage, name)
	}
	if err == nil {
		return nil
	}
	if !exchanged {
		if restore := parent.Link(backup, name); restore != nil {
			keep = true
			return errors.Join(err, restore)
		}
		return err
	}
	// A second editor save may arrive during verification or even during the
	// reverse exchange. Never discard an entry that is no longer our stage.
	if check := unchanged(parent, name, staged); check != nil {
		keep = true
		return errors.Join(err, check)
	}
	if restore := swapNames(dir.Fd(), name, backup); restore != nil {
		keep = true
		return errors.Join(err, restore)
	}
	if check := unchanged(parent, backup, staged); check != nil {
		keep = true
		return errors.Join(err, check)
	}
	return err
}

func (t *tree) verifyDisplaced(parent *os.Root, rel, saved string, old version, oldPerm fs.FileMode) error {
	name := filepath.Base(saved)
	before, err := parent.Lstat(name)
	if err != nil {
		return err
	}
	if before.Mode().Perm() != oldPerm {
		return conflict(rel)
	}
	current, _, err := t.readVersion(saved, io.Discard)
	if err != nil {
		return err
	}
	if current != old {
		return conflict(rel)
	}
	if err = t.allowed(rel); err != nil {
		return err
	}
	if err = unchanged(parent, name, before); err != nil {
		return err
	}
	return t.ctx.Err()
}

func unchanged(parent *os.Root, name string, before fs.FileInfo) error {
	after, err := parent.Lstat(name)
	if err != nil {
		return err
	}
	if !sameFileState(before, after) {
		return conflict(name)
	}
	return nil
}

func sameFileState(a, b os.FileInfo) bool {
	return os.SameFile(a, b) && a.Size() == b.Size() && a.Mode() == b.Mode() && compareFileTime(modificationTime(a), modificationTime(b)) == 0
}
