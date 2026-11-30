//go:build windows

package main

import "os/exec"

func openBrowser(url string) error {
	cmd := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url)
	applyHiddenWindow(cmd)
	return cmd.Start()
}

func openPath(path string) error {
	cmd := exec.Command("explorer.exe", path)
	applyHiddenWindow(cmd)
	return cmd.Start()
}
