package policy

import (
	"encoding/json"
	"testing"
)

func TestCredentialCeilingSurvivesRoundTrip(t *testing.T) {
	request := &Policy{Version: 1, AllowDomains: []string{"api.example.org"}, Secrets: []string{"BUILD_TOKEN"}}
	for _, secrets := range [][]string{nil, {}} {
		data, err := json.Marshal(Policy{Version: 1, Secrets: secrets})
		if err != nil {
			t.Fatal(err)
		}
		var ceiling Policy
		if err = json.Unmarshal(data, &ceiling); err != nil {
			t.Fatal(err)
		}
		if _, err = Restrict(request, &ceiling); err == nil {
			t.Fatal("credential granted by empty ceiling")
		}
	}
	ceiling := &Policy{Version: 1, AllowDomains: []string{"API.EXAMPLE.ORG."}, Secrets: []string{"BUILD_TOKEN"}}
	if _, err := Restrict(request, ceiling); err != nil {
		t.Fatal(err)
	}
	if ceiling.AllowDomains[0] != "API.EXAMPLE.ORG." || request.Network != "" {
		t.Fatal("caller-owned policy changed")
	}
}

func TestMasksRequireStableAncestors(t *testing.T) {
	for _, tc := range []struct {
		path         string
		writable, ok bool
	}{
		{"/workspace/account", false, true}, {"/project/account/private", false, false},
		{"/workspace/nested/private", false, false}, {"/cache/nested/private", false, false},
		{"/etc/config/value", false, true}, {"/etc/config/value", true, false},
		{"/dev", false, false}, {"/proc", false, false}, {"/proc/self/fd", false, false},
	} {
		p := Policy{DenyRead: []string{tc.path}}
		if got := p.ValidateMasks(tc.writable, "/project", []string{"/cache"}); (got == nil) != tc.ok {
			t.Errorf("%s writable=%t: %v", tc.path, tc.writable, got)
		}
	}
}
