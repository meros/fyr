//go:build !unix

package rootrun

import "os"

func ownedBy(os.FileInfo, int) bool { return false }
