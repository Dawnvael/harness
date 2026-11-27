//go:build unix

package harness

import "golang.org/x/sys/unix"

// Regular files are still checked after opening; a substituted FIFO must not
// block an observer request while we acquire the file descriptor.
const mapReadFlags = unix.O_RDONLY | unix.O_NONBLOCK
