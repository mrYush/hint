//go:build hint_mount

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// launch runs inside the existing kill-on-close Job. The child inherits that Job.
func launch(args []string) int {
	code, err := runContainer(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "sandbox unavailable; command did not start:", err)
		return 1
	}
	return int(code)
}

func runContainer(args []string) (exitCode uint32, resultErr error) {
	if len(args) != 3 {
		return 0, fmt.Errorf("expected package SID, workspace and command")
	}
	sid, err := windows.StringToSid(args[0])
	if err != nil {
		return 0, err
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return 0, err
	}
	exe, err := windows.UTF16PtrFromString(filepath.Join(system, "cmd.exe"))
	if err != nil {
		return 0, err
	}
	line, err := windows.UTF16PtrFromString(`cmd.exe /D /S /C "` + args[2] + `"`)
	if err != nil {
		return 0, err
	}
	dir, err := windows.UTF16PtrFromString(args[1])
	if err != nil {
		return 0, err
	}
	attrs, err := windows.NewProcThreadAttributeList(3)
	if err != nil {
		return 0, err
	}
	defer attrs.Delete()
	capabilities := struct {
		SID             *windows.SID
		Capabilities    *windows.SIDAndAttributes
		Count, Reserved uint32
	}{SID: sid}
	const securityCapabilities = 0x20009
	if err = attrs.Update(securityCapabilities, unsafe.Pointer(&capabilities), unsafe.Sizeof(capabilities)); err != nil {
		return 0, err
	}
	const allPackagesPolicy = 0x2000f
	optOut := uint32(1)
	if err = attrs.Update(allPackagesPolicy, unsafe.Pointer(&optOut), unsafe.Sizeof(optOut)); err != nil {
		return 0, err
	}
	handles := []windows.Handle{windows.Handle(os.Stdin.Fd()), windows.Handle(os.Stdout.Fd()), windows.Handle(os.Stderr.Fd())}
	for _, h := range handles {
		if err = windows.SetHandleInformation(h, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
			return 0, err
		}
	}
	if err = attrs.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&handles[0]), uintptr(len(handles))*unsafe.Sizeof(handles[0])); err != nil {
		return 0, err
	}
	si := windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Flags = windows.STARTF_USESTDHANDLES
	si.StdInput, si.StdOutput, si.StdErr = handles[0], handles[1], handles[2]
	var pi windows.ProcessInformation
	if err = windows.CreateProcess(exe, line, nil, nil, true, windows.EXTENDED_STARTUPINFO_PRESENT, nil, dir, &si.StartupInfo, &pi); err != nil {
		return 0, fmt.Errorf("create AppContainer process: %w", err)
	}
	runtime.KeepAlive(capabilities)
	runtime.KeepAlive(handles)
	defer func() { resultErr = errors.Join(resultErr, windows.CloseHandle(pi.Process)) }()
	if err = windows.CloseHandle(pi.Thread); err != nil {
		return 0, err
	}
	if _, err = windows.WaitForSingleObject(pi.Process, windows.INFINITE); err != nil {
		return 0, err
	}
	var code uint32
	err = windows.GetExitCodeProcess(pi.Process, &code)
	return code, err
}
