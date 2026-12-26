package agent

import (
	"net"
	"testing"
)

func TestClassifyNATType(t *testing.T) {
	cases := []struct {
		name      string
		direct    bool
		mapping   string
		filtering string
		want      string
	}{
		{"open internet", true, natMappingEndpointIndependent, natFilteringEndpointIndependent, natTypeOpenInternet},
		{"open with basic stun", true, "", "", natTypeOpenInternet},
		{"open behind stateful firewall", true, natMappingEndpointIndependent, natFilteringAddressPortDependent, natTypeSymmetricFirewall},
		{"full cone NAT1", false, natMappingEndpointIndependent, natFilteringEndpointIndependent, natTypeFullCone},
		{"restricted cone NAT2", false, natMappingEndpointIndependent, natFilteringAddressDependent, natTypeRestrictedCone},
		{"port restricted NAT3", false, natMappingEndpointIndependent, natFilteringAddressPortDependent, natTypePortRestrictedCone},
		{"cone nat unknown filter", false, natMappingEndpointIndependent, "", natTypeConeNAT},
		{"symmetric NAT4", false, natMappingAddressPortDependent, natFilteringAddressPortDependent, natTypeSymmetric},
		{"generic NAT fallback", false, "", "", natTypeNAT},
	}
	for _, tc := range cases {
		if got := classifyNATType(tc.direct, tc.mapping, tc.filtering); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestIsPublicSTUNAddr(t *testing.T) {
	if isPublicSTUNAddr(net.ParseIP("10.48.0.11"), 443) {
		t.Fatal("private RFC1918 address should not be treated as public STUN address")
	}
	if !isPublicSTUNAddr(net.ParseIP("15.197.250.192"), 3479) {
		t.Fatal("public IPv4 address should be valid")
	}
	if !isPublicSTUNAddr(net.ParseIP("2606:4700:4700::1111"), 3478) {
		t.Fatal("public IPv6 address should be valid")
	}
}
