package process

import "strings"

// AppendImageEnv appends named assignments from an OCI image, preserving their order.
// A bare key supplies no value in the image and does not inherit from the host.
func AppendImageEnv(env, imageEnv []string) []string {
	for _, entry := range imageEnv {
		if key, _, ok := strings.Cut(entry, "="); ok && key != "" {
			env = append(env, entry)
		}
	}
	return env
}
