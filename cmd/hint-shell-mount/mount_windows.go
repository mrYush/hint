//go:build hint_mount

package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/rpc"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/mrYush/hint/internal/sandbox/workspacefs"
	"github.com/winfsp/go-winfsp"
	"github.com/winfsp/go-winfsp/gofs"
	"golang.org/x/sys/windows"
)

// WinFsp's FUSE compatibility layer copies the DACL but drops the mandatory integrity label.
// Use the native security callbacks so every object retains the job-specific SID and low label.
type volumeData interface {
	winfsp.BehaviourBase
	winfsp.BehaviourCreate
	winfsp.BehaviourOverwrite
	winfsp.BehaviourCleanup
	winfsp.BehaviourReadDirectory
	winfsp.BehaviourGetFileInfo
	winfsp.BehaviourSetBasicInfo
	winfsp.BehaviourSetFileSize
	winfsp.BehaviourRead
	winfsp.BehaviourWrite
	winfsp.BehaviourFlush
	winfsp.BehaviourCanDelete
	winfsp.BehaviourRename
	winfsp.BehaviourDefaultOptions
}

type windowsVolume struct {
	volumeData
	sd    *windows.SECURITY_DESCRIPTOR
	files *remoteFS
}

func (v *windowsVolume) GetSecurityByName(_ *winfsp.FileSystemRef, name string, _ winfsp.GetSecurityByNameFlags) (uint32, *windows.SECURITY_DESCRIPTOR, error) {
	info, err := v.files.Stat(name)
	if err != nil {
		return 0, nil, err
	}
	attr := uint32(windows.FILE_ATTRIBUTE_NORMAL)
	if info.IsDir() {
		attr = windows.FILE_ATTRIBUTE_DIRECTORY
	}
	return attr, v.sd, nil
}

func (v *windowsVolume) GetSecurity(_ *winfsp.FileSystemRef, _ uintptr) (*windows.SECURITY_DESCRIPTOR, error) {
	return v.sd, nil
}

func (v *windowsVolume) GetVolumeInfo(_ *winfsp.FileSystemRef, info *winfsp.FSP_FSCTL_VOLUME_INFO) error {
	r, err := v.files.call(workspacefs.Request{Op: "space", Path: "/"})
	if err == nil {
		info.TotalSize = r.BlockSize * r.Blocks
		info.FreeSize = r.BlockSize * r.Available
	}
	return err
}

func mountVolume(args []string, client *rpc.Client, done <-chan struct{}) error {
	if len(args) != 3 {
		return fs.ErrInvalid
	}
	sd, err := windows.SecurityDescriptorFromString(args[2])
	if err != nil {
		return err
	}
	files := &remoteFS{client: client, probe: "/" + args[1]}
	data, ok := gofs.New(files).(volumeData)
	if !ok {
		return errors.New("incompatible WinFsp filesystem adapter")
	}
	host, err := winfsp.Mount(&windowsVolume{volumeData: data, files: files, sd: sd}, args[0], winfsp.FileSystemName("HintWorkspace"))
	if err != nil {
		return err
	}
	<-done
	host.Unmount()
	return nil
}

type remoteFS struct {
	client *rpc.Client
	probe  string
}

func (f *remoteFS) call(q workspacefs.Request) (workspacefs.Reply, error) {
	var r workspacefs.Reply
	if err := f.client.Call("Workspace.Call", q, &r); err != nil {
		return r, err
	}
	switch r.Error {
	case "":
		return r, nil
	case "denied":
		return r, fs.ErrPermission
	case "missing":
		return r, fs.ErrNotExist
	case "exists":
		return r, fs.ErrExist
	case "invalid":
		return r, fs.ErrInvalid
	default:
		return r, fmt.Errorf("workspace %s failed", q.Op)
	}
}

type metadata struct{ entry workspacefs.Entry }

func (i metadata) Name() string { return i.entry.Name }
func (i metadata) IsDir() bool  { return i.entry.Directory }
func (i metadata) Mode() fs.FileMode {
	if i.IsDir() {
		return fs.ModeDir | 0700
	}
	return fs.FileMode(i.entry.Mode)
}

func (i metadata) Size() int64        { return i.entry.Size }
func (i metadata) ModTime() time.Time { return time.Unix(0, i.entry.Modified) }
func (metadata) Sys() any             { return nil }

// WinFsp supplies volume-relative names using Windows separators.
func mountPath(name string) string {
	if name == "" {
		return "/"
	}
	return filepath.ToSlash(name)
}

func (f *remoteFS) Stat(name string) (os.FileInfo, error) {
	path := mountPath(name)
	if path == f.probe {
		return metadata{workspacefs.Entry{Name: filepath.Base(name), Mode: 0400}}, nil
	}
	r, err := f.call(workspacefs.Request{Op: "stat", Path: path})
	if err != nil {
		return nil, err
	}
	r.Entry.Name = filepath.Base(name)
	return metadata{r.Entry}, nil
}

func (f *remoteFS) Mkdir(name string, mode os.FileMode) error {
	_, err := f.call(workspacefs.Request{Op: "mkdir", Path: mountPath(name), Mode: uint32(mode.Perm())})
	return err
}

func (f *remoteFS) Rename(from, to string) error {
	_, err := f.call(workspacefs.Request{Op: "rename", Path: mountPath(from), Target: mountPath(to)})
	return err
}

func (f *remoteFS) Remove(name string) error {
	info, err := f.Stat(name)
	if err != nil {
		return err
	}
	op := "remove"
	if info.IsDir() {
		op = "rmdir"
	}
	_, err = f.call(workspacefs.Request{Op: op, Path: mountPath(name)})
	return err
}

func (f *remoteFS) OpenFile(name string, flags int, mode os.FileMode) (gofs.File, error) {
	info, err := f.Stat(name)
	path := mountPath(name)
	if err == nil && info.IsDir() {
		if flags&os.O_EXCL != 0 {
			return nil, fs.ErrExist
		}
		return &remoteFile{fs: f, name: name, dir: true}, nil
	}
	if path == f.probe {
		if flags != os.O_RDONLY {
			return nil, fs.ErrPermission
		}
		return &remoteFile{fs: f, name: name}, nil
	}
	q := workspacefs.Request{Op: "open", Path: path, Read: flags&os.O_WRONLY == 0, Write: flags&(os.O_RDWR|os.O_WRONLY) != 0, Mode: uint32(mode.Perm())}
	if flags&os.O_CREATE != 0 && (flags&os.O_EXCL != 0 || errors.Is(err, fs.ErrNotExist)) {
		q.Op = "create"
	} else if err != nil {
		return nil, err
	}
	r, err := f.call(q)
	if q.Op == "create" && flags&os.O_EXCL == 0 && errors.Is(err, fs.ErrExist) {
		q.Op = "open"
		r, err = f.call(q)
	}
	if err != nil {
		return nil, err
	}
	file := &remoteFile{fs: f, id: r.ID, name: name}
	if flags&os.O_TRUNC != 0 {
		if err = file.Truncate(0); err != nil {
			return nil, errors.Join(err, file.Close())
		}
	}
	return file, nil
}

type remoteFile struct {
	fs      *remoteFS
	name    string
	id      uint64
	dir     bool
	mu      sync.Mutex
	offset  int64
	entries []os.FileInfo
	listed  bool
}

func (f *remoteFile) Stat() (os.FileInfo, error) {
	if f.id == 0 {
		return f.fs.Stat(f.name)
	}
	r, err := f.fs.call(workspacefs.Request{Op: "stat", ID: f.id})
	if err != nil {
		return nil, err
	}
	r.Entry.Name = filepath.Base(f.name)
	return metadata{r.Entry}, nil
}

func (f *remoteFile) Close() error {
	if f.id == 0 {
		return nil
	}
	_, err := f.fs.call(workspacefs.Request{Op: "release", ID: f.id})
	return err
}

func (f *remoteFile) Sync() error {
	if f.id == 0 {
		return nil
	}
	_, err := f.fs.call(workspacefs.Request{Op: "sync", ID: f.id})
	return err
}

func (f *remoteFile) Truncate(n int64) error {
	if f.id == 0 {
		return fs.ErrPermission
	}
	_, err := f.fs.call(workspacefs.Request{Op: "truncate", ID: f.id, Offset: n})
	return err
}

func (f *remoteFile) ReadAt(buf []byte, off int64) (int, error) {
	if f.id == 0 {
		return 0, io.EOF
	}
	n := 0
	for n < len(buf) {
		size := min(len(buf)-n, workspacefs.MaxIO)
		r, err := f.fs.call(workspacefs.Request{Op: "read", ID: f.id, Offset: off + int64(n), Size: size})
		if err != nil {
			return n, err
		}
		count := copy(buf[n:], r.Data)
		n += count
		if count < size {
			return n, io.EOF
		}
	}
	return n, nil
}

func (f *remoteFile) WriteAt(buf []byte, off int64) (int, error) {
	return f.writeChunks("write", buf, off)
}
func (f *remoteFile) Append(buf []byte) (int, error) { return f.writeChunks("append", buf, 0) }
func (f *remoteFile) ConstrainedWriteAt(buf []byte, off int64) (int, error) {
	return f.writeChunks("write-in-file", buf, off)
}

func (f *remoteFile) writeChunks(op string, buf []byte, off int64) (int, error) {
	if f.id == 0 {
		return 0, fs.ErrPermission
	}
	n := 0
	for n < len(buf) {
		size := min(len(buf)-n, workspacefs.MaxIO)
		r, err := f.fs.call(workspacefs.Request{Op: op, ID: f.id, Offset: off + int64(n), Data: buf[n : n+size]})
		n += r.N
		if err != nil {
			return n, err
		}
		if r.N != size {
			if op == "write-in-file" {
				return n, nil
			}
			return n, io.ErrShortWrite
		}
	}
	return n, nil
}

func (f *remoteFile) Read(b []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n, err := f.ReadAt(b, f.offset)
	f.offset += int64(n)
	return n, err
}

func (f *remoteFile) Write(b []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n, err := f.WriteAt(b, f.offset)
	f.offset += int64(n)
	return n, err
}

func (f *remoteFile) Seek(offset int64, whence int) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		offset += f.offset
	case io.SeekEnd:
		info, err := f.Stat()
		if err != nil {
			return 0, err
		}
		offset += info.Size()
	default:
		return 0, fs.ErrInvalid
	}
	if offset < 0 {
		return 0, fs.ErrInvalid
	}
	f.offset = offset
	return offset, nil
}

func (f *remoteFile) Readdir(count int) ([]os.FileInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.dir {
		return nil, windows.STATUS_NOT_A_DIRECTORY
	}
	if !f.listed {
		r, err := f.fs.call(workspacefs.Request{Op: "list", Path: mountPath(f.name)})
		if err != nil {
			return nil, err
		}
		for _, item := range r.Entries {
			f.entries = append(f.entries, metadata{item})
		}
		f.listed = true
	}
	if count > 0 && len(f.entries) == 0 {
		return nil, io.EOF
	}
	n := len(f.entries)
	if count > 0 {
		n = min(n, count)
	}
	out := f.entries[:n]
	f.entries = f.entries[n:]
	return out, nil
}
