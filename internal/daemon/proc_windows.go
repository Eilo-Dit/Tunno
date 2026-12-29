//go:build windows

package daemon

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"
)

const (
	createNoWindow          = 0x08000000
	lockfileExclusiveLock   = 0x00000002
	lockfileFailImmediately = 0x00000001
	errWinLockViolation     = syscall.Errno(33)
)

var (
	kernel32DLL   = syscall.NewLazyDLL("kernel32.dll")
	procLockEx    = kernel32DLL.NewProc("LockFileEx")
	procUnlockEx  = kernel32DLL.NewProc("UnlockFileEx")
)

func setDetachedProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | createNoWindow,
	}
}

func lockFile(path string, nonBlock bool) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	flags := uintptr(lockfileExclusiveLock)
	if nonBlock {
		flags |= lockfileFailImmediately
	}
	var ov syscall.Overlapped
	r1, _, callErr := procLockEx.Call(f.Fd(), flags, 0, 1, 0, uintptr(unsafe.Pointer(&ov)))
	if r1 == 0 {
		_ = f.Close()
		if callErr == errWinLockViolation {
			return nil, errLockBusy
		}
		return nil, callErr
	}
	return f, nil
}

func unlockFile(f *os.File) {
	if f == nil {
		return
	}
	var ov syscall.Overlapped
	_, _, _ = procUnlockEx.Call(f.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(&ov)))
	_ = f.Close()
}

func terminatePID(pid int) {
	if pid <= 0 || pid == os.Getpid() {
		return
	}
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
}
