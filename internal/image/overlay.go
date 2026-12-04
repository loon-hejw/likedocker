package image

import (
	"fmt"
	"strings"
)

// buildOverlayOptions builds the mount option string. lowers is ordered
// top (highest priority) first, base last — matching overlayfs lowerdir order.
func buildOverlayOptions(lowers []string, upper, work string) string {
	escape := strings.NewReplacer("\\", "\\\\", ",", "\\,", ":", "\\:")
	paths := make([]string, len(lowers))
	for i, p := range lowers {
		paths[i] = escape.Replace(p)
	}
	return fmt.Sprintf("lowerdir=%s,upperdir=%s,workdir=%s",
		strings.Join(paths, ":"), escape.Replace(upper), escape.Replace(work))
}
