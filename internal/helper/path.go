/**
 * @Author Awen
 * @Date 2025/04/04
 * @Email wengaolng@gmail.com
 **/

package helper

import (
	"fmt"
	"path"
	"path/filepath"
)

// GetResourceDirAbsPath 。
func GetResourceDirAbsPath() string {
	return path.Join(GetPWD(), "resources")
}

// ResourceFilePath joins dir and file onto the resource directory and
// verifies that the result lies strictly inside it. It rejects values such
// as "../../etc" that would otherwise escape the resource directory.
func ResourceFilePath(dir, file string) (string, error) {
	root := filepath.Clean(GetResourceDirAbsPath())
	p := filepath.Join(root, dir, file)
	if p == root || !IsSubPath(p, root) {
		return "", fmt.Errorf("resource path %q is outside the resource directory", filepath.Join(dir, file))
	}
	return p, nil
}
