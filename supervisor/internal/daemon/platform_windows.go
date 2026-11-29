//go:build windows

package daemon

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	kernel32DLL         = syscall.NewLazyDLL("kernel32.dll")
	procGetDiskFreeExW  = kernel32DLL.NewProc("GetDiskFreeSpaceExW")
)

func freeDiskMB(dir string) int64 {
	ptr, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return 0
	}
	var freeBytes uint64
	ret, _, _ := procGetDiskFreeExW.Call(
		uintptr(unsafe.Pointer(ptr)),
		uintptr(unsafe.Pointer(&freeBytes)),
		0,
		0,
	)
	if ret == 0 {
		return 0
	}
	return int64(freeBytes / (1024 * 1024))
}

func terminateOSProcess(p *os.Process) error {
	if p == nil {
		return nil
	}
	return p.Kill()
}
