//go:build !windows && !linux && !darwin && !freebsd && !openbsd

package terminal

import "errors"

func startLocalProcess(string, []string, string) (localProcess, error) {
	return nil, errors.New("local terminals are not supported on this platform")
}
