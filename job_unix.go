//go:build !windows

package main

func newKillJob() (uintptr, error) {
	return 0, nil
}

func assignProcessToJob(job uintptr, pid int) error {
	return nil
}

func closeJob(job uintptr) {
}
