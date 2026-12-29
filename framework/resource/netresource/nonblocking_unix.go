//go:build unix

package netresource

import "golang.org/x/sys/unix"

func setNonBlocking(fd uintptr) error {
	return unix.SetNonblock(int(fd), true)
}
