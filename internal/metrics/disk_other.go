//go:build !linux && !darwin

package metrics

import "errors"

// diskUsage is not implemented for this platform; the collector
// reports zero disk values instead of failing.
func diskUsage(path string) (Disk, error) {
	return Disk{Path: path}, errors.New("disk usage not supported on this platform")
}
