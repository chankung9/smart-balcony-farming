//go:build !windows

package telemetry

import "fmt"

func processCPUNanoseconds() (uint64, error) {
	return 0, fmt.Errorf("process CPU measurement is implemented only for Windows")
}

func allocatedFileBytes(string) (int64, error) {
	return 0, fmt.Errorf("file allocation measurement is implemented only for Windows")
}

func freeDiskBytes(string) (uint64, error) {
	return 0, fmt.Errorf("disk free-space measurement is implemented only for Windows")
}
