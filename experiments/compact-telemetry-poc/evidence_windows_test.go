//go:build windows

package telemetry

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

var kernel32 = syscall.NewLazyDLL("kernel32.dll")
var getProcessTimes = kernel32.NewProc("GetProcessTimes")
var getFileInformationByHandleEx = kernel32.NewProc("GetFileInformationByHandleEx")
var getDiskFreeSpaceEx = kernel32.NewProc("GetDiskFreeSpaceExW")

func freeDiskBytes(path string) (uint64, error) {
	dir, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var available uint64
	ok, _, callErr := getDiskFreeSpaceEx.Call(uintptr(unsafe.Pointer(dir)), uintptr(unsafe.Pointer(&available)), 0, 0)
	if ok == 0 {
		return 0, fmt.Errorf("GetDiskFreeSpaceExW: %w", callErr)
	}
	return available, nil
}

func processCPUNanoseconds() (uint64, error) {
	var creation, exit, kernel, user syscall.Filetime
	ok, _, err := getProcessTimes.Call(^uintptr(0), uintptr(unsafe.Pointer(&creation)),
		uintptr(unsafe.Pointer(&exit)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user)))
	if ok == 0 {
		return 0, fmt.Errorf("GetProcessTimes: %w", err)
	}
	ticks := func(t syscall.Filetime) uint64 { return uint64(t.HighDateTime)<<32 | uint64(t.LowDateTime) }
	return (ticks(kernel) + ticks(user)) * 100, nil
}

func allocatedFileBytes(path string) (int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	var info struct {
		AllocationSize int64
		EndOfFile      int64
		NumberOfLinks  uint32
		DeletePending  byte
		Directory      byte
	}
	ok, _, callErr := getFileInformationByHandleEx.Call(file.Fd(), 1, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info))
	if ok == 0 {
		return 0, fmt.Errorf("GetFileInformationByHandleEx: %w", callErr)
	}
	return info.AllocationSize, nil
}
