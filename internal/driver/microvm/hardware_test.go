package microvm

import (
	"strings"
	"testing"
)

func TestPCIDeviceAndConfidentialValidation(t *testing.T) {
	if err := (PCIDevice{BDF: "0000:65:00.0", IOMMUGroup: 12}).Validate(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []PCIDevice{
		{BDF: ""},
		{BDF: "65:00.0"},
		{BDF: "0000:65:00.8"},
		{BDF: "0000:65:00.0", IOMMUGroup: -1},
	} {
		if err := bad.Validate(); err == nil {
			t.Fatalf("expected error for %+v", bad)
		}
	}

	validDigest := strings.Repeat("a", 64)
	if err := (ConfidentialConfig{Kind: TEESEVSNP, AttestationURL: "https://attest.internal", InitDataSHA256: validDigest}).Validate(); err != nil {
		t.Fatal(err)
	}
	if err := (ConfidentialConfig{Kind: TEETDX}).Validate(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []ConfidentialConfig{
		{Kind: "sgx"},
		{Kind: TEESEVSNP, AttestationURL: "http://insecure.local"},
		{Kind: TEETDX, InitDataSHA256: "not-a-digest"},
	} {
		if err := bad.Validate(); err == nil {
			t.Fatalf("expected error for %+v", bad)
		}
	}
}
