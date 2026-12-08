package uploads

import (
	"errors"
	"strconv"
	"strings"
)

var (
	ErrInvalidRange  = errors.New("uploads: invalid range")
	ErrUnsatisfiable = errors.New("uploads: range not satisfiable")
)

type Span struct {
	Start  int64
	Length int64
}

func (s Span) Last() int64 {
	return s.Start + s.Length - 1
}

func ParseRange(header string, size int64) (Span, bool, error) {
	header = strings.TrimSpace(header)
	if header == "" {
		return Span{Length: size}, false, nil
	}

	unit, spec, found := strings.Cut(header, "=")
	if !found || !strings.EqualFold(strings.TrimSpace(unit), "bytes") {
		return Span{Length: size}, false, nil
	}

	spec = strings.TrimSpace(spec)
	if strings.Contains(spec, ",") {
		return Span{Length: size}, false, nil
	}

	from, to, found := strings.Cut(spec, "-")
	if !found {
		return Span{}, false, ErrInvalidRange
	}

	from, to = strings.TrimSpace(from), strings.TrimSpace(to)

	switch {
	case from == "" && to == "":
		return Span{}, false, ErrInvalidRange
	case from == "":
		count, ok := number(to)
		if !ok {
			return Span{}, false, ErrInvalidRange
		}

		if count == 0 || size == 0 {
			return Span{}, false, ErrUnsatisfiable
		}

		count = min(count, size)

		return Span{Start: size - count, Length: count}, true, nil
	}

	start, ok := number(from)
	if !ok {
		return Span{}, false, ErrInvalidRange
	}

	end := size - 1

	if to != "" {
		last, ok := number(to)
		if !ok || last < start {
			return Span{}, false, ErrInvalidRange
		}

		end = min(last, end)
	}

	if start >= size {
		return Span{}, false, ErrUnsatisfiable
	}

	return Span{Start: start, Length: end - start + 1}, true, nil
}

func ContentRange(span Span, size int64) string {
	return "bytes " + strconv.FormatInt(span.Start, 10) + "-" + strconv.FormatInt(span.Last(), 10) + "/" + strconv.FormatInt(size, 10)
}

func UnsatisfiedRange(size int64) string {
	return "bytes */" + strconv.FormatInt(size, 10)
}

func number(text string) (int64, bool) {
	if text == "" {
		return 0, false
	}

	for _, char := range text {
		if char < '0' || char > '9' {
			return 0, false
		}
	}

	value, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 1<<63 - 1, true
	}

	return value, true
}
