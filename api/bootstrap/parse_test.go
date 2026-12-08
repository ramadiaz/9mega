package bootstrap

import "testing"

func TestParseProxiesRejectsInvalidEntries(t *testing.T) {
	if _, err := parseProxies("172.18.0.0/16, ,10.0.0.1"); err != nil {
		t.Fatal(err)
	}

	if _, err := parseProxies("172.18.0.0/99"); err == nil {
		t.Fatal("an invalid CIDR must be rejected")
	}
}
