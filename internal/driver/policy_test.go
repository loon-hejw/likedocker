package driver

import (
	"testing"

	"github.com/hejw/likedocker/internal/policy"
)

func TestWorkspaceGuestValidatesWritableRootMasks(t *testing.T) {
	for _, tc := range []struct {
		path     string
		accepted bool
	}{
		{"/var/tmp/secret", true}, {"/var/tmp/sub/secret", false}, {"/etc/custom/secret", false},
	} {
		s := Spec{Driver: MicroVM, Mode: ModeSession, Policy: &policy.Policy{Version: 1, DenyRead: []string{tc.path}}}
		if err := ApplyPolicy(&s); (err == nil) != tc.accepted {
			t.Errorf("%s: %v", tc.path, err)
		}
	}
}
