//go:build windows

package daemon

import (
	"io"
	"os"
	"os/exec"
)

func fileInode(_ os.FileInfo) uint64 {
	return 0
}

func startInteractivePTY(_, _ int) (
	writeFn func([]byte) error,
	reszFn func(rows, cols int) error,
	closeFn func() error,
	reader io.ReadCloser,
	waitFn func() error,
	err error,
) {
	cmd := exec.Command("cmd.exe")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = pw.Close()
		_ = pr.Close()
		return nil, nil, nil, nil, nil, err
	}
	return func(p []byte) error {
			_, wErr := stdin.Write(p)
			return wErr
		},
		func(_, _ int) error { return nil },
		func() error {
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			_ = stdin.Close()
			return pw.Close()
		},
		pr,
		func() error {
			err := cmd.Wait()
			_ = pw.Close()
			return err
		},
		nil
}
