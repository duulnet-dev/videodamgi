package main

import (
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

const createNoWindow = 0x08000000

func prepareCmd(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

// yt-dlp는 안에서 프로그램을 더 띄우기 때문에 딸린 것까지 함께 꺼요.
func killTree(c *exec.Cmd) {
	k := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(c.Process.Pid))
	prepareCmd(k)
	if k.Run() != nil {
		c.Process.Kill()
	}
}

func openBrowser(u string) { exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start() }

func openFolder(dir, file string) {
	c := exec.Command("explorer.exe")
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe "` + dir + `"`}
	if file != "" {
		c.SysProcAttr.CmdLine = `explorer.exe /select,"` + file + `"`
	}
	c.Start()
}

// downloadsDir는 다운로드 폴더를 다른 드라이브로 옮긴 경우까지 찾아요.
func downloadsDir(home string) string {
	c := exec.Command("powershell", "-NoProfile", "-Command", "[Console]::OutputEncoding=[Text.Encoding]::UTF8;(New-Object -ComObject Shell.Application).NameSpace('shell:Downloads').Self.Path")
	prepareCmd(c)
	if b, err := c.Output(); err == nil {
		if p := strings.TrimSpace(string(b)); filepath.IsAbs(p) {
			return p
		}
	}
	return filepath.Join(home, "Downloads")
}
