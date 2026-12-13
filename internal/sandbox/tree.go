//go:build (darwin && !ios) || windows || (linux && !android)

package sandbox

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/mrYush/hint/internal/tool"
)

// An intentional exclusion is different from failing to read an ordinary output.
var errExcluded = errors.New("entry excluded from the sandbox view")

// Pin both sides before transferring data. Never follow a job-provided path on the host.
type tree struct {
	private         bool
	ctx             context.Context
	root            tool.Root
	anchor          *os.Root
	canonical       string
	volume          uint64
	caseInsensitive bool
	denied          []string
}

func pin(ctx context.Context, root tool.Root) (*tree, error) {
	if _, err := root.ResolveExact("."); err != nil {
		return nil, err
	}
	anchor, err := os.OpenRoot(root.Dir())
	if err != nil {
		return nil, err
	}
	a, err := anchor.Stat(".")
	if err == nil {
		var b os.FileInfo
		b, err = root.Stat(root.Dir())
		if err == nil && !os.SameFile(a, b) {
			err = fs.ErrPermission
		}
	}
	if err != nil {
		return nil, errors.Join(err, anchor.Close())
	}
	f, err := anchor.Open(".")
	if err != nil {
		return nil, errors.Join(err, anchor.Close())
	}
	canonical, volume, _, err := identity(f)
	if err = errors.Join(err, f.Close()); err != nil {
		return nil, errors.Join(err, anchor.Close())
	}
	insensitive, err := volumeCaseInsensitive(root.Dir())
	if err != nil {
		return nil, errors.Join(err, anchor.Close())
	}
	denied := root.DeniedUnder(root.Dir())
	for i := range denied {
		denied[i] = strings.ToLower(denied[i])
	}
	return &tree{ctx: ctx, root: root, anchor: anchor, canonical: canonical, volume: volume, caseInsensitive: insensitive, denied: denied}, nil
}

func (v *tree) resolve(path string) (string, error) {
	if err := v.ctx.Err(); err != nil {
		return "", err
	}
	if path == "/" {
		path = "."
	} else {
		if !strings.HasPrefix(path, "/") {
			return "", fs.ErrPermission
		}
		path = path[1:]
		for _, name := range strings.Split(path, "/") {
			if name == "" || strings.HasPrefix(name, ".") || strings.ContainsRune(name, 0) || !filepath.IsLocal(name) {
				return "", fs.ErrPermission
			}
			// On Unix these are literal filename bytes. Windows can interpret
			// them as separators, alternate streams or aliases of another name.
			if runtime.GOOS == "windows" && (strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") || strings.ContainsAny(name, "\\:")) {
				return "", fs.ErrPermission
			}
		}
	}
	rel := filepath.FromSlash(path)
	if v.protected(rel) {
		return "", fs.ErrPermission
	}
	_, err := v.root.ResolveExact(rel)
	return rel, err
}

func samePath(a, b string, insensitive bool) bool {
	if insensitive {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// An editor can move or replace a file between OpenFile and the first
// identity check. Retry only when the name no longer refers to this handle.
func (v *tree) excludedOrRenamed(f *os.File, rel string) error {
	current, err := v.anchor.Lstat(rel)
	if errors.Is(err, fs.ErrNotExist) {
		return unstable(rel)
	}
	if err != nil {
		return err
	}
	opened, err := f.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(opened, current) {
		return unstable(rel)
	}
	return errExcluded
}

// checkHandle verifies the kernel's spelling and identity before using an opened object.
// Aliases, reparse points, other volumes and multiply linked files stay outside the view.
func (v *tree) checkHandle(f *os.File, rel string) (os.FileInfo, error) {
	name, volume, singleLink, err := identity(f)
	if err != nil {
		return nil, err
	}
	if !samePath(name, filepath.Join(v.canonical, rel), v.caseInsensitive) {
		return nil, v.excludedOrRenamed(f, rel)
	}
	if _, err = v.root.ResolveExact(rel); err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.IsDir() && (!info.Mode().IsRegular() || !singleLink) {
		return nil, v.excludedOrRenamed(f, rel)
	}
	if volume != v.volume {
		return nil, errExcluded
	}
	return info, nil
}

func (v *tree) parent(rel string) (*os.Root, error) {
	dir := filepath.Dir(rel)
	p, err := v.anchor.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	f, err := p.Open(".")
	if err == nil {
		_, err = v.checkHandle(f, dir)
		err = errors.Join(err, f.Close())
	}
	if err != nil {
		return nil, errors.Join(err, p.Close())
	}
	return p, nil
}

func (v *tree) open(rel string, flags int, mode fs.FileMode) (f *os.File, info os.FileInfo, err error) {
	p, err := v.parent(rel)
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		err = errors.Join(err, p.Close())
		if err != nil && f != nil {
			err = errors.Join(err, f.Close())
			f = nil
		}
	}()
	name := filepath.Base(rel)
	if flags&os.O_CREATE == 0 {
		i, e := p.Lstat(name)
		if e != nil {
			return nil, nil, e
		}
		if !i.IsDir() && !i.Mode().IsRegular() {
			return nil, nil, errExcluded
		}
	}
	f, err = p.OpenFile(name, flags|safeOpenFlags, mode.Perm())
	if err != nil {
		return nil, nil, err
	}
	info, err = v.checkHandle(f, rel)
	return f, info, err
}

func (v *tree) protected(rel string) bool {
	path := strings.ToLower(filepath.ToSlash(rel))
	for _, d := range v.denied {
		if path == d || strings.HasPrefix(path, d+"/") {
			return true
		}
	}
	return false
}
