//go:build !unix

package netresource

import "errors"

func setNonBlocking(fd uintptr) error {
	return errors.New("netresource.setNonBlocking not implemented on this platform, FD-listening not available")
}
