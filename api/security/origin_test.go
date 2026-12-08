package security

import "testing"

func TestParseOrigins(t *testing.T) {
	got, err := ParseOrigins("https://9mega.xann.my.id/, ,HTTP://LocalHost:3002")
	if err != nil || len(got) != 2 || got[0] != "https://9mega.xann.my.id" || got[1] != "http://localhost:3002" {
		t.Fatalf("got %v, %v", got, err)
	}

	for _, bad := range []string{"*", "9mega.xann.my.id", "https://a.example/path", "ftp://a.example"} {
		if _, err := ParseOrigins(bad); err == nil {
			t.Fatalf("%q must be rejected", bad)
		}
	}
}
