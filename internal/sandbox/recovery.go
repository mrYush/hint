//go:build (darwin && !ios) || windows || (linux && !android)

package sandbox

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Retry while the command may still be setting the output permissions.
type unreadableOutputs []string

func (u unreadableOutputs) Error() string {
	return fmt.Sprintf("cannot read sandbox output %q (%d unreadable)", u[0], len(u))
}

func (unreadableOutputs) Unwrap() error { return errUnstable }

// After the process has stopped, isolate unreadable files without changing
// their permissions or retaining the whole project and temporary profile.
func (m *mirror) recoverOutputs(paths unreadableOutputs) (keep bool, err error) {
	job, err := os.OpenRoot(m.jobDir)
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, job.Close()) }()
	if err = job.Mkdir("recovery", 0700); err != nil {
		return false, err
	}
	for _, rel := range paths {
		if e := m.recoverFile(job, rel); e != nil {
			// Bound the diagnostic even when an entire output tree is inaccessible.
			if err == nil {
				err = fmt.Errorf("could not retain %q: %w", rel, e)
			}
			if m.host.ctx.Err() != nil {
				break
			}
			continue
		}
		keep = true
	}
	if stop := m.host.ctx.Err(); stop != nil {
		return false, errors.Join(err, stop)
	}
	if keep {
		err = errors.Join(err, fmt.Errorf("inspect retained files in %q on the core host", filepath.Join(m.jobDir, "recovery")))
	}
	return keep, err
}

func (m *mirror) recoverFile(job *os.Root, rel string) error {
	if err := m.host.allowed(rel); err != nil {
		return err
	}
	if err := m.job.verifyRecoveryFile(rel); err != nil {
		return err
	}
	dst := filepath.Join("recovery", rel)
	if err := job.MkdirAll(filepath.Dir(dst), 0700); err != nil {
		return err
	}
	if err := m.host.ctx.Err(); err != nil {
		return err
	}
	return job.Rename(filepath.Join("work", rel), dst)
}
