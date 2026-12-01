//go:build darwin || linux

package daemon

import (
	"io"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"
)

func fileInode(fi os.FileInfo) uint64 {
	if fi == nil {
		return 0
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && st != nil {
		return st.Ino
	}
	return 0
}

func startInteractivePTY(rows, cols int) (
	writeFn func([]byte) error,
	reszFn func(rows, cols int) error,
	closeFn func() error,
	reader io.ReadCloser,
	waitFn func() error,
	err error,
) {
	master, slave, err := openPTYMasterSlave()
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	_ = unix.IoctlSetWinsize(int(master.Fd()), unix.TIOCSWINSZ, &unix.Winsize{
		Row: uint16(rows),
		Col: uint16(cols),
	})

	shellBin := os.Getenv("SHELL")
	if shellBin == "" {
		shellBin = "/bin/sh"
	}
	cmd := exec.Command(shellBin)
	cmd.Stdin = slave
	cmd.Stdout = slave
	cmd.Stderr = slave
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid:  true,
		Setctty: true,
	}
	if err := cmd.Start(); err != nil {
		_ = slave.Close()
		_ = master.Close()
		return nil, nil, nil, nil, nil, err
	}
	_ = slave.Close()

	return func(p []byte) error {
			_, wErr := master.Write(p)
			return wErr
		},
		func(r, c int) error {
			return unix.IoctlSetWinsize(int(master.Fd()), unix.TIOCSWINSZ, &unix.Winsize{
				Row: uint16(r),
				Col: uint16(c),
			})
		},
		func() error {
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			return master.Close()
		},
		master,
		cmd.Wait,
		nil
}
