//go:build !windows

package daemon

import (
	"os"
	"syscall"
)

func freeDiskMB(dir string) int64 {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(dir, &stat); err == nil {
		return int64(stat.Bavail) * int64(stat.Bsize) / (1024 * 1024)
	}
	return 0
}

func terminateOSProcess(p *os.Process) error {
	if p == nil {
		return nil
	}
	return p.Signal(syscall.SIGTERM)
}
