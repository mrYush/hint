//go:build (darwin && !ios) || windows || (linux && !android)

package sandbox

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/mrYush/hint/internal/tool"
	"github.com/mrYush/hint/internal/workspace"
)

const maxFiles = 100000
const maxBytes = 2 << 30
const workspaceStatus = "Shell network blocked. Filtered copy. Edits sync to the project without undo, even on failure. Deletions stay in the copy."

type version struct {
	Digest   [sha256.Size]byte
	Kind     byte
	Exec     bool
	Modified fileTime
}

func (v version) sameContents(other version) bool {
	return v.Kind == other.Kind && v.Digest == other.Digest && v.Exec == other.Exec
}

type manifest map[string]version

// A destination filesystem can round the modification time during transfer.
type syncedPair struct {
	host    version
	jobTime fileTime
}

func (p syncedPair) jobVersion() version {
	v := p.host
	v.Modified = p.jobTime
	return v
}

// A job never receives the original path as a writable directory.
type mirror struct {
	host, job *tree
	base      map[string]syncedPair
	jobDir    string
	dir       string
	scratch   string
}

func projectAllowed(project, home string) bool {
	inside := func(a, b string) bool { rel, err := filepath.Rel(a, b); return err == nil && filepath.IsLocal(rel) }
	tmp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil || home == "" || inside(project, os.TempDir()) || inside(project, tmp) || inside(project, home) || filepath.Dir(project) == project {
		return false
	}
	if inside(home, project) {
		rel, _ := filepath.Rel(home, project)
		for _, p := range strings.Split(rel, string(filepath.Separator)) {
			if strings.HasPrefix(p, ".") {
				return false
			}
		}
	}
	roots := []string{"/etc", "/proc", "/sys", "/dev", "/run", "/usr", "/lib", "/lib64", "/bin", "/sbin", "/boot", "/var/lib", "/var/run", "/var/log", "/var/cache"}
	switch runtime.GOOS {
	case "darwin":
		roots = append(roots, "/System", "/Library", "/Applications", "/private/etc", "/private/var/db", "/opt/homebrew", filepath.Join(home, "Library"))
	case "windows":
		vol := filepath.VolumeName(project)
		if strings.HasPrefix(vol, "\\\\") {
			return false
		}
		roots = []string{os.Getenv("SystemRoot"), os.Getenv("ProgramFiles"), os.Getenv("ProgramData"), filepath.Join(home, "AppData", "Roaming")}
	}
	for _, system := range roots {
		if system != "" && (inside(project, system) || inside(system, project)) {
			return false
		}
	}
	return true
}

func newMirror(ctx context.Context, root tool.Root) (*mirror, error) {
	home, err := os.UserHomeDir()
	if err != nil || !projectAllowed(root.Dir(), home) {
		return nil, unavailable("choose a project outside home, system and credential-store roots")
	}
	host, err := pin(ctx, root)
	if err != nil {
		return nil, err
	}
	m := &mirror{host: host, base: make(map[string]syncedPair)}
	tmp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		return nil, errors.Join(err, host.anchor.Close())
	}
	m.jobDir, err = os.MkdirTemp(tmp, "hint-shell-")
	if err != nil {
		return nil, errors.Join(err, host.anchor.Close())
	}
	// Only work participates in synchronization. The desktop helpers also
	// receive a private profile directory with the same lifetime as the job.
	m.dir = filepath.Join(m.jobDir, "work")
	m.scratch = filepath.Join(m.jobDir, "scratch")
	for _, path := range []string{m.dir, m.scratch} {
		if err = os.Mkdir(path, 0700); err != nil {
			return nil, errors.Join(err, m.close())
		}
	}
	work, err := tool.NewRoot(m.dir)
	if err != nil {
		return nil, errors.Join(err, m.close())
	}
	m.job, err = pin(ctx, work)
	if err != nil {
		return nil, errors.Join(err, work.Close(), m.close())
	}
	m.job.denied = slices.Clone(host.denied)
	m.job.private = true
	if err = m.sync(); err != nil {
		return nil, errors.Join(err, m.close())
	}
	return m, nil
}

func (m *mirror) close() error {
	return m.cleanup(false)
}

func (m *mirror) cleanup(keepRecovery bool) error {
	var err error
	if m.job != nil {
		err = errors.Join(m.job.anchor.Close(), m.job.root.Close())
	}
	err = errors.Join(err, m.host.anchor.Close())
	if keepRecovery {
		return errors.Join(err, os.RemoveAll(m.dir), os.RemoveAll(m.scratch))
	}
	return errors.Join(err, os.RemoveAll(m.jobDir))
}

func (t *tree) allowed(rel string) error {
	_, err := t.resolve("/" + filepath.ToSlash(rel))
	return err
}

// A filtered or inaccessible entry can also be absent from a scan.
func (t *tree) missing(rel string) bool {
	if t.allowed(rel) != nil {
		return false
	}
	_, err := t.anchor.Lstat(rel)
	return errors.Is(err, fs.ErrNotExist)
}

// Bound cancellation latency while streaming large files.
type checkedReader struct {
	ctx context.Context
	src io.Reader
}

func (r checkedReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.Read(b)
}

func (t *tree) inspect(rel string, w io.Writer) (v version, size int64, err error) {
	if err = t.allowed(rel); err != nil {
		return
	}
	return t.readVersion(rel, w)
}

// readVersion also handles the core's private recovery name under a pinned parent.
func (t *tree) readVersion(rel string, w io.Writer) (v version, size int64, err error) {
	f, i, err := t.open(rel, os.O_RDONLY, 0)
	if err != nil {
		return
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	return t.hashOpened(rel, f, i, w)
}

// hashOpened checks that the same file stayed stable while its contents were read.
func (t *tree) hashOpened(rel string, f *os.File, i fs.FileInfo, w io.Writer) (v version, size int64, err error) {
	if i.IsDir() {
		v.Kind = 'd'
		return
	}
	v.Kind = 'f'
	v.Modified = modificationTime(i)
	v.Exec = i.Mode()&0111 != 0
	v.Digest, size, err = digestContents(checkedReader{t.ctx, f}, w)
	if err == nil {
		after, checkErr := t.checkHandle(f, rel)
		// The handle passed the initial checks. An editor or compiler may
		// have replaced its name during the read. Discard these bytes and
		// let the next scan check the new entry from scratch.
		if onlyError(checkErr, errExcluded) || onlyError(checkErr, fs.ErrNotExist) {
			return v, size, unstable(rel)
		}
		if checkErr != nil {
			return v, size, checkErr
		}
		if size != i.Size() || after.Size() != size || modificationTime(after) != v.Modified {
			return v, size, unstable(rel)
		}
	}
	return
}

func digestContents(r io.Reader, w io.Writer) (digest [sha256.Size]byte, size int64, err error) {
	h := sha256.New()
	size, err = io.Copy(io.MultiWriter(w, h), io.LimitReader(r, maxBytes+1))
	if size > maxBytes {
		err = errors.New("sandbox file too large")
	}
	copy(digest[:], h.Sum(nil))
	return
}

func (t *tree) scan() (manifest, error) {
	out := make(manifest)
	pending := []string{"."}
	var bytes int64
	for len(pending) > 0 {
		dir := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if err := t.ctx.Err(); err != nil {
			return nil, err
		}
		f, _, err := t.open(dir, os.O_RDONLY, 0)
		if dir != "." && onlyError(err, fs.ErrNotExist) {
			return nil, unstable(dir)
		}
		if err != nil {
			return nil, err
		}
		list, err := f.ReadDir(maxFiles + 1)
		if errors.Is(err, io.EOF) {
			err = nil
		}
		if err = errors.Join(err, f.Close()); err != nil {
			return nil, err
		}
		if len(list) > maxFiles {
			return nil, errors.New("sandbox directory limit exceeded")
		}
		for _, entry := range list {
			rel := filepath.Join(dir, entry.Name())
			if strings.HasPrefix(entry.Name(), ".") || entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			if t.private && t.protected(rel) {
				return nil, fmt.Errorf("sandbox refused a write to protected path %q", rel)
			}
			v, n, err := t.inspect(rel, io.Discard)
			switch {
			case err == nil:
			case onlyError(err, errExcluded):
				continue
			case onlyUnstable(err), onlyError(err, fs.ErrNotExist):
				v = version{Kind: '?'}
			case !t.private && onlyError(err, workspace.ErrBoundary):
				// Leave nested roots to their own grant and keep scanning their siblings.
				continue
			case !t.private && (onlyError(err, fs.ErrPermission) || onlyError(err, tool.ErrDenied) || onlyError(err, tool.ErrOutsideRoot)):
				continue
			case t.private && !entry.IsDir() && onlyError(err, fs.ErrPermission):
				// A producer may grant read access only after completing a file.
				v = version{Kind: '!'}
			default:
				return nil, fmt.Errorf("inspect %q: %w", rel, err)
			}
			bytes += n
			if bytes > maxBytes || len(out) >= maxFiles {
				return nil, errors.New("sandbox workspace exceeds 2 GiB or 100000 entries")
			}
			out[rel] = v
			if v.Kind == 'd' {
				pending = append(pending, rel)
			}
		}
	}
	return out, nil
}

func conflict(rel string) error {
	return fmt.Errorf("sandbox synchronization conflict at %q, check the project before retrying", rel)
}

var errUnstable = errors.New("file changed while synchronizing")

func onlyUnstable(err error) bool {
	return onlyError(err, errUnstable)
}

// Do not retry a transient read if rollback, close or cleanup also failed.
func onlyError(err, target error) bool {
	for err != nil {
		if joined, ok := err.(interface{ Unwrap() []error }); ok {
			for _, cause := range joined.Unwrap() {
				if !onlyError(cause, target) {
					return false
				}
			}
			return true
		}
		cause := errors.Unwrap(err)
		if cause == nil {
			return errors.Is(err, target)
		}
		err = cause
	}
	return false
}

func unstable(rel string) error {
	return fmt.Errorf("%w: %q", errUnstable, rel)
}

// Initial and final copies need a stable result. While the command runs the
// next poll retries a busy file without holding up unrelated transfers.
func (m *mirror) sync() error {
	for attempt := 0; ; attempt++ {
		err := m.syncPass()
		if !onlyUnstable(err) || attempt >= 3 {
			return err
		}
		select {
		case <-m.host.ctx.Done():
			return m.host.ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
}

// Only ordinary additions and edits cross the boundary. Removing a name in a
// private build directory never authorizes recursive deletion on the host.
func (m *mirror) syncPass() error {
	h, err := m.host.scan()
	if err != nil {
		return err
	}
	j, err := m.job.scan()
	if err != nil {
		return err
	}
	// Once both sides have removed a name, its next use is a new addition.
	// Keep the baseline for one-sided deletions and temporarily hidden files.
	for p := range m.base {
		if h[p].Kind == 0 && j[p].Kind == 0 && m.host.missing(p) && m.job.missing(p) {
			delete(m.base, p)
		}
	}
	names := make([]string, 0, len(h)+len(j))
	for name := range h {
		names = append(names, name)
	}
	for name := range j {
		if _, ok := h[name]; !ok {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	var pending error
	var unreadable unreadableOutputs
	for _, p := range names {
		a, b := h[p], j[p]
		base := m.base[p]
		oldHost, oldJob := base.host, base.jobVersion()
		var transferErr error
		switch {
		case b.Kind == '!':
			unreadable = append(unreadable, p)
			continue
		case a.Kind == '?' || b.Kind == '?':
			pending = unstable(p)
			continue
		case a == oldHost && b == oldJob:
			continue
		case a == b:
			// Both sides independently reached the same version.
		case a != oldHost && b != oldJob && !a.sameContents(b):
			return conflict(p)
		case a.Kind == 0 && oldHost.Kind != 0:
			return conflict(p)
		case b.Kind == 0 && oldJob.Kind != 0:
			continue
		case a != oldHost:
			// The project timestamp wins when both sides agree on the contents.
			b, transferErr = transfer(m.host, m.job, p, a, b)
		default:
			a, transferErr = transfer(m.job, m.host, p, b, a)
		}
		if onlyUnstable(transferErr) {
			pending = transferErr
			continue
		}
		if transferErr != nil {
			return transferErr
		}
		m.base[p] = syncedPair{host: a, jobTime: b.Modified}
	}
	if len(unreadable) != 0 {
		return errors.Join(unreadable, pending)
	}
	return pending
}

// Synchronization failures revoke the running command. An ordinary nonzero
// exit still publishes completed edits. Cancellation stops all new transfers.
func (m *mirror) watch(cancel context.CancelFunc) func() error {
	stop := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		// Wait between scans so large trees cannot keep the loop permanently busy.
		const interval = 250 * time.Millisecond
		tick := time.NewTimer(interval)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				done <- m.sync()
				return
			case <-m.host.ctx.Done():
				done <- m.host.ctx.Err()
				return
			case <-tick.C:
				if err := m.syncPass(); err != nil && !onlyUnstable(err) {
					cancel()
					done <- err
					return
				}
				tick.Reset(interval)
			}
		}
	}()
	return func() error {
		close(stop)
		err := <-done
		var unreadable unreadableOutputs
		var keep bool
		if errors.As(err, &unreadable) && m.host.ctx.Err() == nil {
			var recoveryErr error
			keep, recoveryErr = m.recoverOutputs(unreadable)
			err = errors.Join(err, recoveryErr)
		}
		if err != nil {
			err = fmt.Errorf("%w: %w", ErrIncompleteSync, err)
		}
		cancel()
		return errors.Join(err, m.cleanup(keep))
	}
}
