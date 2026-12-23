//go:build !windows

package main

import (
	"os/exec"
	"path/filepath"
	"syscall"
)

func prepareCmd(c *exec.Cmd)          { c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }
func killTree(c *exec.Cmd)            { syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
func openBrowser(u string)            { exec.Command("xdg-open", u).Start() }
func openFolder(dir, _ string)        { exec.Command("xdg-open", dir).Start() }
func downloadsDir(home string) string { return filepath.Join(home, "Downloads") }
