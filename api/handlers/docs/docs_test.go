package docs_test

import (
	"strings"
	"testing"

	"app/tests"
)

func TestDocsPageIsPublicSinglePage(t *testing.T) {
	client := tests.New(t)

	res := client.Get("/api/docs").AssertOK()

	if !strings.Contains(res.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("content type = %q", res.Header.Get("Content-Type"))
	}

	if !strings.Contains(res.Header.Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatal("missing content security policy")
	}

	for _, want := range []string{"Integration API", "/files/check", "Test vector", "8dfd8cb9f6562175", "Security model", "Authorization: Bearer"} {
		if !strings.Contains(res.Body, want) {
			t.Fatalf("docs page is missing %q", want)
		}
	}
}
