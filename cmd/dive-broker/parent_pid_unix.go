//go:build !windows

package main

import "os"

func actualParentPID() (int, error) {
	return os.Getppid(), nil
}
