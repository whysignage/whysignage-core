//go:build !windows

package main

import "context"

func runAsWindowsServiceIfNeeded(_ func(context.Context) error) (bool, error) {
	return false, nil
}
