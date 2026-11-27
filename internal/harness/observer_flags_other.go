//go:build !unix

package harness

import "os"

const mapReadFlags = os.O_RDONLY
