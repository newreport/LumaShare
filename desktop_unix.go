//go:build !windows

package main

import (
	"os/exec"
	"runtime"
)

func desktopOpenCommand(target string) *exec.Cmd {
	if runtime.GOOS == "darwin" {
		return exec.Command("open", target)
	}
	return exec.Command("xdg-open", target)
}

func openBrowser(url string) error {
	return desktopOpenCommand(url).Start()
}

func openPath(path string) error {
	return desktopOpenCommand(path).Start()
}
