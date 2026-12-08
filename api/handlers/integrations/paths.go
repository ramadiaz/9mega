package integrations

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

const segmentLimit = 255

var externalIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

var suffixPattern = regexp.MustCompile(`[^A-Za-z0-9]`)

var errInvalidPath = errors.New("Folder path is invalid")

func segmentsOf(raw string) ([]string, error) {
	var segments []string

	for part := range strings.SplitSeq(raw, "/") {
		part = strings.TrimSpace(part)

		switch {
		case part == "":
			continue
		case part == "." || part == "..":
			return nil, errInvalidPath
		case utf8.RuneCountInString(part) > segmentLimit:
			return nil, errInvalidPath
		case strings.ContainsFunc(part, func(char rune) bool { return char < 0x20 || char == 0x7f || char == '\\' }):
			return nil, errInvalidPath
		}

		segments = append(segments, part)
	}

	return segments, nil
}

func suffixOf(externalID string) string {
	cleaned := suffixPattern.ReplaceAllString(externalID, "")

	return cleaned[:min(len(cleaned), 8)]
}
