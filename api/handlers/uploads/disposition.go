package uploads

import (
	"mime"
	"strings"
	"unicode/utf8"
)

const attrChars = "!#$&+-.^_`|~"

func isAttrChar(char byte) bool {
	return char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' || strings.IndexByte(attrChars, char) >= 0
}

func encodeExtended(name string) string {
	const digits = "0123456789ABCDEF"

	var out strings.Builder

	for index := 0; index < len(name); index++ {
		char := name[index]
		if isAttrChar(char) {
			out.WriteByte(char)

			continue
		}

		out.WriteByte('%')
		out.WriteByte(digits[char>>4])
		out.WriteByte(digits[char&15])
	}

	return out.String()
}

func asciiFallback(name string) string {
	var out strings.Builder

	for _, char := range name {
		switch {
		case char < 0x20 || char == 0x7f || char > 0x7e:
			out.WriteByte('_')
		case char == '"' || char == '\\' || char == '%' || char == '/':
			out.WriteByte('_')
		default:
			out.WriteRune(char)
		}
	}

	fallback := strings.TrimSpace(out.String())
	if fallback == "" || strings.Trim(fallback, "_.") == "" {
		return "berkas"
	}

	return fallback
}

func ContentDisposition(kind, name string) string {
	if !utf8.ValidString(name) {
		name = strings.ToValidUTF8(name, "_")
	}

	name = strings.Map(func(char rune) rune {
		if char < 0x20 || char == 0x7f {
			return '_'
		}

		return char
	}, name)

	return kind + `; filename="` + asciiFallback(name) + `"; filename*=UTF-8''` + encodeExtended(name)
}

func baseType(contentType string) string {
	if parsed, _, err := mime.ParseMediaType(contentType); err == nil {
		return parsed
	}

	return strings.ToLower(strings.TrimSpace(contentType))
}

func InlineSafe(contentType string) bool {
	switch kind := baseType(contentType); kind {
	case "image/jpeg", "image/png", "image/gif", "image/webp", "image/bmp", "image/avif",
		"application/pdf", "text/plain", "text/csv", "application/json":
		return true
	default:
		return strings.HasPrefix(kind, "video/") || strings.HasPrefix(kind, "audio/")
	}
}
