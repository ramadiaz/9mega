package uploads

import (
	"errors"
	"testing"
)

func TestParseRange(t *testing.T) {
	cases := []struct {
		name    string
		header  string
		size    int64
		span    Span
		partial bool
		err     error
	}{
		{"none", "", 100, Span{0, 100}, false, nil},
		{"closed", "bytes=0-9", 100, Span{0, 10}, true, nil},
		{"middle", "bytes=10-19", 100, Span{10, 10}, true, nil},
		{"open end", "bytes=90-", 100, Span{90, 10}, true, nil},
		{"suffix", "bytes=-10", 100, Span{90, 10}, true, nil},
		{"suffix larger than file", "bytes=-500", 100, Span{0, 100}, true, nil},
		{"end beyond size is clamped", "bytes=50-9999", 100, Span{50, 50}, true, nil},
		{"whole file", "bytes=0-99", 100, Span{0, 100}, true, nil},
		{"last byte", "bytes=99-99", 100, Span{99, 1}, true, nil},
		{"spaces", " bytes = 5-6 ", 100, Span{5, 2}, true, nil},
		{"uppercase unit", "BYTES=5-6", 100, Span{5, 2}, true, nil},
		{"start at size", "bytes=100-", 100, Span{}, false, ErrUnsatisfiable},
		{"start beyond size", "bytes=150-160", 100, Span{}, false, ErrUnsatisfiable},
		{"zero suffix", "bytes=-0", 100, Span{}, false, ErrUnsatisfiable},
		{"empty file", "bytes=0-", 0, Span{}, false, ErrUnsatisfiable},
		{"empty file suffix", "bytes=-5", 0, Span{}, false, ErrUnsatisfiable},
		{"reversed", "bytes=20-10", 100, Span{}, false, ErrInvalidRange},
		{"letters", "bytes=a-b", 100, Span{}, false, ErrInvalidRange},
		{"negative start", "bytes=-5-10", 100, Span{}, false, ErrInvalidRange},
		{"no dash", "bytes=5", 100, Span{}, false, ErrInvalidRange},
		{"only dash", "bytes=-", 100, Span{}, false, ErrInvalidRange},
		{"huge number", "bytes=99999999999999999999-", 100, Span{}, false, ErrUnsatisfiable},
		{"unknown unit is ignored", "items=1-2", 100, Span{0, 100}, false, nil},
		{"multiple ranges are ignored", "bytes=0-1,5-6", 100, Span{0, 100}, false, nil},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			span, partial, err := ParseRange(c.header, c.size)

			if !errors.Is(err, c.err) {
				t.Fatalf("err = %v, want %v", err, c.err)
			}

			if err == nil && (span != c.span || partial != c.partial) {
				t.Fatalf("got %+v partial=%v, want %+v partial=%v", span, partial, c.span, c.partial)
			}
		})
	}
}

func TestContentRange(t *testing.T) {
	if got := ContentRange(Span{Start: 10, Length: 5}, 100); got != "bytes 10-14/100" {
		t.Fatalf("got %q", got)
	}

	if got := UnsatisfiedRange(100); got != "bytes */100" {
		t.Fatalf("got %q", got)
	}
}

func TestContentDisposition(t *testing.T) {
	cases := []struct{ kind, name, want string }{
		{"attachment", "laporan.pdf", `attachment; filename="laporan.pdf"; filename*=UTF-8''laporan.pdf`},
		{"inline", "foto liburan.jpg", `inline; filename="foto liburan.jpg"; filename*=UTF-8''foto%20liburan.jpg`},
		{"attachment", "résumé é.txt", `attachment; filename="r_sum_ _.txt"; filename*=UTF-8''r%C3%A9sum%C3%A9%20%C3%A9.txt`},
		{"attachment", `a"b\c.txt`, `attachment; filename="a_b_c.txt"; filename*=UTF-8''a%22b%5Cc.txt`},
		{"attachment", "日本.txt", `attachment; filename="__.txt"; filename*=UTF-8''%E6%97%A5%E6%9C%AC.txt`},
		{"attachment", "a\r\nb", `attachment; filename="a__b"; filename*=UTF-8''a__b`},
		{"attachment", "日本", `attachment; filename="berkas"; filename*=UTF-8''%E6%97%A5%E6%9C%AC`},
	}

	for _, c := range cases {
		got := ContentDisposition(c.kind, c.name)
		if got != c.want {
			t.Errorf("ContentDisposition(%q) = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestInlineSafe(t *testing.T) {
	safe := []string{"image/png", "application/pdf", "text/plain; charset=utf-8", "video/mp4", "audio/mpeg", "application/json"}
	unsafe := []string{"image/svg+xml", "text/html", "text/html; charset=utf-8", "application/xhtml+xml", "application/octet-stream", "application/zip", "text/xml"}

	for _, kind := range safe {
		if !InlineSafe(kind) {
			t.Errorf("%s should be inline safe", kind)
		}
	}

	for _, kind := range unsafe {
		if InlineSafe(kind) {
			t.Errorf("%s must not be inline", kind)
		}
	}
}

func TestSafeName(t *testing.T) {
	cases := map[string]string{
		"a.txt":      "a.txt",
		"..":         "_",
		"../etc":     "__etc",
		"a/b":        "a_b",
		`a\b`:        "a_b",
		"":           "berkas",
		".":          "berkas",
		"x\x00y":     "xy",
		"  spasi  ":  "spasi",
		"C:name.txt": "C_name.txt",
	}

	for in, want := range cases {
		if got := SafeName(in); got != want {
			t.Errorf("SafeName(%q) = %q, want %q", in, got, want)
		}
	}
}
