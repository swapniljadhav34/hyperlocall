//go:build !linux && !darwin

package sentinel

// freePercent is not measured on this system (Sentinel runs on Linux in production).
func freePercent(string) (int, error) { return 0, errNoDiskInfo }
