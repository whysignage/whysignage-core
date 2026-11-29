//go:build darwin

package daemon

import (
	"bytes"
	"os"
	"unsafe"

	"golang.org/x/sys/unix"
)

func openPTYMasterSlave() (*os.File, *os.File, error) {
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, err
	}
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, master.Fd(), uintptr(unix.TIOCPTYGRANT), 0); errno != 0 {
		_ = master.Close()
		return nil, nil, errno
	}
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, master.Fd(), uintptr(unix.TIOCPTYUNLK), 0); errno != 0 {
		_ = master.Close()
		return nil, nil, errno
	}
	var nameBuf [128]byte
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, master.Fd(), uintptr(unix.TIOCPTYGNAME), uintptr(unsafe.Pointer(&nameBuf[0]))); errno != 0 {
		_ = master.Close()
		return nil, nil, errno
	}
	idx := bytes.IndexByte(nameBuf[:], 0)
	if idx < 0 {
		idx = len(nameBuf)
	}
	slaveName := string(nameBuf[:idx])
	slave, err := os.OpenFile(slaveName, os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		_ = master.Close()
		return nil, nil, err
	}
	return master, slave, nil
}
