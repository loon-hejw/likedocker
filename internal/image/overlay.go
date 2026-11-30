package image

import (
	"fmt"
	"strings"
)

// buildOverlayOptions builds the mount option string. lowers is ordered
// top (highest priority) first, base last — matching overlayfs lowerdir order.
func buildOverlayOptions(lowers []string, upper, work string) string {
	return fmt.Sprintf("lowerdir=%s,upperdir=%s,workdir=%s",
		strings.Join(lowers, ":"), upper, work)
}
