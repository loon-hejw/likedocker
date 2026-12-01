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
		{"/dev", false, false}, {"/proc", false, false}, {"/proc/self/fd", false, false}, {"/proc/1/fd", false, false},
	} {
		p := Policy{DenyRead: []string{tc.path}}
		if got := p.ValidateMasks(tc.writable, "/project", []string{"/cache"}); (got == nil) != tc.ok {
			t.Errorf("%s writable=%t: %v", tc.path, tc.writable, got)
		}
	}
}

func TestCanonicalDomainSuffixAndResourceLimits(t *testing.T) {
	for name, valid := range map[string]bool{
		"api.example.org": true, "x.xn--p1ai": true, "unit.test.": true,
		"127.1": false, "0177.0.0.1": false, "0x08.0x08.0x08.0x08": false, "x.xn--0": false,
	} {
		if _, err := Domain(name); (err == nil) != valid {
			t.Errorf("Domain(%q): %v", name, err)
		}
	}
	atLimit := Policy{Version: 1, CPUs: 32, MemoryMiB: 131072, DiskGiB: 1024, PidsMax: 65536}
	if err := atLimit.Normalize(); err != nil {
		t.Fatal(err)
	}
	for _, bump := range []func(*Policy){
		func(p *Policy) { p.CPUs++ }, func(p *Policy) { p.MemoryMiB++ },
		func(p *Policy) { p.DiskGiB++ }, func(p *Policy) { p.PidsMax++ },
	} {
		p := atLimit
		bump(&p)
		if p.Normalize() == nil {
			t.Fatalf("accepted excessive policy %+v", p)
		}
	}
}
