//go:build !windows

package main

import (
	"os/exec"
	"runtime"
	"syscall"
)

// Its own session, so it outlives this server and the agent's turn.
func startDetached(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

func hideWindow(cmd *exec.Cmd) {}

func stopProcess(pid int) { syscall.Kill(pid, syscall.SIGTERM) }

func openBrowser(url string) error {
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	return exec.Command(opener, url).Run()
}
