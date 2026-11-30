//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

const (
	jobObjectExtendedLimitInformation = 9
	jobObjectLimitKillOnJobClose      = 0x00002000
	processSetQuota                   = 0x0100
	processTerminate                  = 0x0001
)

type jobBasicLimitInformation struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}

type ioCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

type jobExtendedLimitInformation struct {
	BasicLimitInformation jobBasicLimitInformation
	IOInfo                ioCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

func newKillJob() (uintptr, error) {
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	create := kernel32.NewProc("CreateJobObjectW")
	setInfo := kernel32.NewProc("SetInformationJobObject")
	handle, _, callErr := create.Call(0, 0)
	if handle == 0 {
		return 0, callErr
	}
	info := jobExtendedLimitInformation{}
	info.BasicLimitInformation.LimitFlags = jobObjectLimitKillOnJobClose
	ok, _, callErr := setInfo.Call(
		handle,
		jobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		unsafe.Sizeof(info),
	)
	if ok == 0 {
		_, _, _ = kernel32.NewProc("CloseHandle").Call(handle)
		return 0, callErr
	}
	return handle, nil
}

func assignProcessToJob(job uintptr, pid int) error {
	if job == 0 || pid <= 0 {
		return nil
	}
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	openProcess := kernel32.NewProc("OpenProcess")
	assign := kernel32.NewProc("AssignProcessToJobObject")
	closeHandle := kernel32.NewProc("CloseHandle")
	procHandle, _, callErr := openProcess.Call(processSetQuota|processTerminate, 0, uintptr(pid))
	if procHandle == 0 {
		return callErr
	}
	defer closeHandle.Call(procHandle)
	ok, _, callErr := assign.Call(job, procHandle)
	if ok == 0 {
		return callErr
	}
	return nil
}

func closeJob(job uintptr) {
	if job != 0 {
		_, _, _ = syscall.NewLazyDLL("kernel32.dll").NewProc("CloseHandle").Call(job)
	}
}
