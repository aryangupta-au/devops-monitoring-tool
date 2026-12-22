//go:build linux || darwin

package metrics

import "syscall"

// diskUsage reports filesystem usage via statfs. FreeBytes uses
// Bavail (space available to unprivileged users) rather than Bfree,
// which is what an operator actually cares about.
func diskUsage(path string) (Disk, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return Disk{}, err
	}
	blockSize := uint64(stat.Bsize)
	total := stat.Blocks * blockSize
	free := stat.Bavail * blockSize
	used := uint64(0)
	if total > free {
		used = total - free
	}
	return Disk{
		Path:       path,
		TotalBytes: total,
		FreeBytes:  free,
		UsedBytes:  used,
		Percent:    percent(used, total),
	}, nil
}
