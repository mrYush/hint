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
	if err = t.ctx.Err(); err != nil {
		return published, err
	}
	want.Modified, err = stampFile(f, want.Modified)
	if err != nil {
		return published, err
	}
	_, err = t.checkHandle(f, rel)
	return want, err
}

// Stamp the open file and retain the time the filesystem stored.
func stampFile(f *os.File, modified fileTime) (fileTime, error) {
	if err := setFileModTime(f, modified); err != nil {
		return modified, fmt.Errorf("set modification time: %w", err)
	}
	info, err := f.Stat()
	if err != nil {
		return modified, err
	}
	return modificationTime(info), nil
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
	if !os.SameFile(before, after) || before.Size() != after.Size() || before.Mode() != after.Mode() || modificationTime(before) != modificationTime(after) {
		return conflict(name)
	}
	return nil
}
