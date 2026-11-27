//go:build unix

package main

import (
	"os"
	"os/exec"
	"syscall"
)

func execAgent(argv []string) error {
	path, err := exec.LookPath(argv[0])
	if err != nil {
		return err
	}
	return syscall.Exec(path, argv, os.Environ())
}
