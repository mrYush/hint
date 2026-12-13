//go:build (darwin && !ios) || (linux && !android)

package sandbox

import "syscall"

// Lstat can check an unreadable file without granting the core read access.
func (t *tree) verifyRecoveryFile(rel string) error {
	info, err := t.anchor.Lstat(rel)
	if err != nil {
		return err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || st.Nlink != 1 || uint64(st.Dev) != t.volume { //nolint:unconvert // Darwin uses int32 for Dev and Linux uses uint64.
		return errExcluded
	}
	return nil
}
