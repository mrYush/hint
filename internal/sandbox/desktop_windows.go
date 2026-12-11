package sandbox

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

func desktopDependencies() (string, error) {
	dir, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return "", err
	}
	helper := filepath.Join(dir, "Hint", "Sandbox", "hint-shell-mount.exe")
	if _, err := exec.LookPath(helper); err != nil {
		return "", fmt.Errorf("install WinFsp and the desktop sandbox helper at %s", helper)
	}
	return helper, nil
}

func desktopSystemRoots(project string) []string {
	var roots []string
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_Windows, windows.FOLDERID_ProgramFiles, windows.FOLDERID_ProgramFilesX86, windows.FOLDERID_ProgramData, windows.FOLDERID_RoamingAppData} {
		if dir, err := windows.KnownFolderPath(id, 0); err == nil {
			roots = append(roots, dir)
		}
	}
	// Keep the credential stores private while permitting projects in the local temp directory.
	local, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err == nil {
		rel, e := filepath.Rel(filepath.Join(local, "Temp"), project)
		if e != nil || rel == "." || !filepath.IsLocal(rel) {
			roots = append(roots, local)
		}
	}

	return roots
}

// Reserve drive letters across concurrent jobs until their mounts have been released.
var driveMu sync.Mutex
var reservedDrives uint32

func reserveDrive() (string, func(), error) {
	driveMu.Lock()
	defer driveMu.Unlock()
	used, err := windows.GetLogicalDrives()
	if err != nil {
		return "", nil, err
	}
	for letter := 'Z'; letter >= 'D'; letter-- {
		bit := uint32(1) << (letter - 'A')
		if (used|reservedDrives)&bit == 0 {
			reservedDrives |= bit
			return string(letter) + ":", func() { driveMu.Lock(); reservedDrives &^= bit; driveMu.Unlock() }, nil
		}
	}
	return "", nil, errors.New("no available drive letter for WinFsp")
}

func prepareDesktop(helper string) (desktopJob, error) {
	// CreateProcess needs LOCALAPPDATA in the launcher's environment to resolve the AppContainer profile.
	localAppData, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		return desktopJob{}, fmt.Errorf("resolve LocalAppData for AppContainer launch: %w", err)
	}
	dll := windows.NewLazySystemDLL("userenv.dll")
	create := dll.NewProc("CreateAppContainerProfile")
	del := dll.NewProc("DeleteAppContainerProfile")
	if err := create.Find(); err != nil {
		return desktopJob{}, err
	}
	if err := del.Find(); err != nil {
		return desktopJob{}, err
	}
	name, err := windows.UTF16PtrFromString("Hint.Job." + rand.Text())
	if err != nil {
		return desktopJob{}, err
	}
	var sid *windows.SID
	hr, _, _ := create.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)), 0, 0, uintptr(unsafe.Pointer(&sid)))
	runtime.KeepAlive(name)
	if hr != 0 {
		return desktopJob{}, fmt.Errorf("create AppContainer profile: HRESULT %#x", hr)
	}
	packageSID := sid.String()
	freeErr := windows.FreeSid(sid)
	cleanup := func() error {
		hr, _, _ := del.Call(uintptr(unsafe.Pointer(name)))
		if hr != 0 {
			return fmt.Errorf("remove AppContainer profile: HRESULT %#x", hr)
		}
		return nil
	}
	if freeErr != nil {
		return desktopJob{}, errors.Join(freeErr, cleanup())
	}
	token, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return desktopJob{}, errors.Join(err, cleanup())
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return desktopJob{}, errors.Join(err, cleanup())
	}
	mount, releaseDrive, err := reserveDrive()
	if err != nil {
		return desktopJob{}, errors.Join(err, cleanup())
	}
	owner := token.User.Sid.String()
	acl := "O:" + owner + "G:" + owner + "D:P(A;;FA;;;" + owner + ")(A;;FA;;;" + packageSID + ")S:(ML;;NW;;;LW)"
	env := []string{"SystemRoot=" + filepath.Dir(system), "PATH=" + system, "ComSpec=" + filepath.Join(system, "cmd.exe")}
	j := desktopJob{helper: helper, mount: mount, env: env, opts: []string{acl}, cleanup: func() error { releaseDrive(); return cleanup() }}
	j.shell = func(ctx context.Context, script string) (*exec.Cmd, func() error, error) {
		if strings.IndexByte(script, 0) >= 0 {
			return nil, nil, fmt.Errorf("invalid command")
		}
		cmd := exec.CommandContext(ctx, helper, "run", packageSID, mount+`\`, script)
		cmd.Env = append(env, "LOCALAPPDATA="+localAppData)
		cmd.Dir = filepath.Dir(helper)
		return cmd, func() error { return nil }, nil
	}
	return j, nil
}
