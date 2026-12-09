//go:build linux || darwin

package sentinel

import "syscall"

// freePercent returns the free space of the disk holding path, in whole percent.
func freePercent(path string) (int, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, err
	}
	if st.Blocks == 0 {
		return 0, errNoDiskInfo
	}
	return int(st.Bavail * 100 / st.Blocks), nil
}
