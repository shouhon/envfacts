//go:build !windows

package scan

import "os"

func readDirectory(path string) ([]os.DirEntry, error) {
	return os.ReadDir(path)
}
