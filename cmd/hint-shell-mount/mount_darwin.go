//go:build hint_mount

package main

import (
	"fmt"
	"log"
	"net/rpc"
	"os"
	"time"

	"github.com/mrYush/hint/internal/sandbox/workspacefs"
	"github.com/winfsp/cgofuse/fuse"
)

type mount struct {
	fuse.FileSystemBase
	client *rpc.Client
	probe  string
	trace  *log.Logger
}

func (m *mount) call(q workspacefs.Request) (workspacefs.Reply, int) {
	var r workspacefs.Reply
	if err := m.client.Call("Workspace.Call", q, &r); err != nil {
		return r, -fuse.EIO
	}
	switch r.Error {
	case "":
		return r, 0
	case "denied":
		return r, -fuse.EACCES
	case "missing":
		return r, -fuse.ENOENT
	case "exists":
		return r, -fuse.EEXIST
	case "invalid":
		return r, -fuse.EINVAL
	default:
		return r, -fuse.EIO
	}
}

func attrs(e workspacefs.Entry) fuse.Stat_t {
	mode := uint32(fuse.S_IFREG)
	if e.Directory {
		mode = fuse.S_IFDIR
	}
	t := fuse.NewTimespec(time.Unix(0, e.Modified))
	perm := e.Mode

	return fuse.Stat_t{Ino: e.Inode, Mode: mode | perm, Size: e.Size, Nlink: 1, Uid: uint32(os.Getuid()), Gid: uint32(os.Getgid()), Atim: t, Mtim: t, Ctim: t}
}

func valid(id uint64) uint64 {
	if id == ^uint64(0) {
		return 0
	}
	return id
}

func (m *mount) Getattr(path string, st *fuse.Stat_t, id uint64) (code int) {
	if m.trace != nil {
		m.trace.Printf("Getattr begin path=%q handle=%d rpc_id=%d", path, id, valid(id))
		defer func() {
			m.trace.Printf("Getattr end path=%q handle=%d code=%d ino=%d mode=%#o size=%d", path, id, code, st.Ino, st.Mode, st.Size)
		}()
	}
	if path == m.probe {
		*st = fuse.Stat_t{Mode: fuse.S_IFREG | 0400, Nlink: 1}
		return 0
	}
	r, e := m.call(workspacefs.Request{Op: "stat", Path: path, ID: valid(id)})
	if m.trace != nil {
		m.trace.Printf("Getattr RPC path=%q error=%q code=%d ino=%d size=%d", path, r.Error, e, r.Entry.Inode, r.Entry.Size)
	}
	if e == 0 {
		*st = attrs(r.Entry)
	}
	return e
}

func (m *mount) Readdir(path string, fill func(string, *fuse.Stat_t, int64) bool, _ int64, _ uint64) int {
	r, e := m.call(workspacefs.Request{Op: "list", Path: path})
	if e != 0 {
		return e
	}
	if !fill(".", nil, 0) || !fill("..", nil, 0) {
		return 0
	}
	for _, item := range r.Entries {
		st := attrs(item)
		if !fill(item.Name, &st, 0) {
			break
		}
	}
	return 0
}

func (m *mount) open(op, path string, flags int, mode uint32) (int, uint64) {
	access := flags & fuse.O_ACCMODE
	r, e := m.call(workspacefs.Request{Op: op, Path: path, Mode: mode, Write: access != fuse.O_RDONLY, Read: access != fuse.O_WRONLY})
	if e == 0 && flags&fuse.O_TRUNC != 0 {
		if e = m.Truncate(path, 0, r.ID); e != 0 {
			m.Release(path, r.ID)
			return e, 0
		}
	}
	return e, r.ID
}

func (m *mount) Open(p string, flags int) (int, uint64) { return m.open("open", p, flags, 0) }
func (m *mount) Create(p string, flags int, mode uint32) (int, uint64) {
	return m.open("create", p, flags, mode)
}

func (m *mount) Mknod(p string, mode uint32, _ uint64) int {
	if mode&fuse.S_IFMT != fuse.S_IFREG {
		return -fuse.EACCES
	}
	e, id := m.Create(p, fuse.O_WRONLY, mode)
	if e == 0 {
		e = m.Release(p, id)
	}
	return e
}

func (m *mount) Read(_ string, b []byte, off int64, id uint64) int {
	total := 0
	for total < len(b) {
		size := min(len(b)-total, workspacefs.MaxIO)
		r, e := m.call(workspacefs.Request{Op: "read", ID: id, Offset: off + int64(total), Size: size})
		if e != 0 {
			return e
		}
		n := copy(b[total:], r.Data)
		total += n
		if n < size {
			break
		}
	}
	return total
}

func (m *mount) Write(_ string, b []byte, off int64, id uint64) int {
	total := 0
	for total < len(b) {
		size := min(len(b)-total, workspacefs.MaxIO)
		r, e := m.call(workspacefs.Request{Op: "write", ID: id, Offset: off + int64(total), Data: b[total : total+size]})
		if e != 0 {
			return e
		}
		if r.N != size {
			return -fuse.EIO
		}
		total += r.N
	}
	return total
}

func (m *mount) Release(_ string, id uint64) int {
	_, e := m.call(workspacefs.Request{Op: "release", ID: id})
	return e
}

func (m *mount) Fsync(_ string, _ bool, id uint64) int {
	_, e := m.call(workspacefs.Request{Op: "sync", ID: id})
	return e
}

func (m *mount) Flush(string, uint64) int { return 0 }
func (m *mount) Truncate(p string, n int64, id uint64) int {
	_, e := m.call(workspacefs.Request{Op: "truncate", Path: p, Offset: n, ID: valid(id)})
	return e
}

func (m *mount) Mkdir(p string, mode uint32) int {
	_, e := m.call(workspacefs.Request{Op: "mkdir", Path: p, Mode: mode})
	return e
}

func (m *mount) Unlink(p string) int {
	_, e := m.call(workspacefs.Request{Op: "remove", Path: p})
	return e
}

func (m *mount) Rmdir(p string) int {
	_, e := m.call(workspacefs.Request{Op: "rmdir", Path: p})
	return e
}

func (m *mount) Rename(p, to string) int {
	_, e := m.call(workspacefs.Request{Op: "rename", Path: p, Target: to})
	return e
}

func (m *mount) Chmod(p string, mode uint32) int {
	_, e := m.call(workspacefs.Request{Op: "chmod", Path: p, Mode: mode})
	return e
}

// Chown accepts only the ownership already reported by the mount and never mutates the host.
func (m *mount) Chown(p string, uid, gid uint32) int {
	if uid != ^uint32(0) && uid != uint32(os.Getuid()) || gid != ^uint32(0) && gid != uint32(os.Getgid()) {
		return -fuse.EACCES
	}
	return m.Getattr(p, &fuse.Stat_t{}, 0)
}

func (m *mount) Statfs(_ string, st *fuse.Statfs_t) int {
	r, e := m.call(workspacefs.Request{Op: "space", Path: "/"})
	if e == 0 {
		*st = fuse.Statfs_t{Bsize: r.BlockSize, Frsize: r.BlockSize, Blocks: r.Blocks, Bfree: r.Free, Bavail: r.Available, Namemax: 255}
	}
	return e
}

func (m *mount) Opendir(path string) (int, uint64) {
	var st fuse.Stat_t
	e := m.Getattr(path, &st, 0)
	if e == 0 && st.Mode&fuse.S_IFMT != fuse.S_IFDIR {
		return -fuse.ENOTDIR, 0
	}
	return e, 0
}

func (m *mount) Releasedir(string, uint64) int { return 0 }

func mountVolume(args []string, client *rpc.Client, done <-chan struct{}) error {
	var properties workspacefs.Properties
	if err := client.Call("Workspace.Properties", struct{}{}, &properties); err != nil {
		return fmt.Errorf("workspace properties: %w", err)
	}
	m := &mount{client: client, probe: "/" + args[1]}
	if os.Getenv("HINT_MOUNT_TRACE") == "1" {
		m.trace = log.New(os.Stderr, "hint-shell-mount ", log.Ldate|log.Ltime|log.Lmicroseconds|log.LUTC)
		m.trace.Printf("mount case_insensitive=%t options=%q", properties.CaseInsensitive, args[2:])
	}
	host := fuse.NewFileSystemHost(m)
	host.SetCapCaseInsensitive(properties.CaseInsensitive)
	go func() { <-done; host.Unmount() }()
	if !host.Mount(args[0], args[2:]) {
		return fmt.Errorf("macFUSE mount failed; Hint requires its kernel extension to be approved and macOS restarted")
	}
	return nil
}
