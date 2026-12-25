package main

import (
	"os/exec"
	"syscall"
)

const createNoWindow = 0x08000000

// detach lets the process outlive the one that started it.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow | syscall.CREATE_NEW_PROCESS_GROUP}
}
