//go:build !windows

package harness

import (
	"os"

	"github.com/google/safeopen"
)

func openMapDir(root, rel string) (*os.File, error) {
	return safeopen.OpenFileBeneath(root, rel, mapReadFlags, 0)
}
