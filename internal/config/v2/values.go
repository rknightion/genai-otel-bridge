// SPDX-License-Identifier: Apache-2.0

package v2

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const sizePattern = "^[0-9]+(B|KiB|MiB|GiB)$"

var byteSize = regexp.MustCompile(sizePattern)

func parseSize(value any) (int, error) {
	if n, ok := value.(int); ok && n >= 0 {
		return n, nil
	}
	s, ok := value.(string)
	if ok && byteSize.MatchString(s) {
		for shift, unit := range []string{"GiB", "MiB", "KiB", "B"} {
			if digits, found := strings.CutSuffix(s, unit); found {
				count, err := strconv.Atoi(digits)
				bits := (3 - shift) * 10
				if err == nil && count <= math.MaxInt>>bits {
					return count << bits, nil
				}
				break
			}
		}
	}
	return 0, errors.New("expected a whole number of bytes or a size such as 512B or 16KiB")
}

// scalar checks the native YAML type before adapting a source-specific
// setting to the runtime's string representation. No error echoes the value.
func (f Field) scalar(value any) (any, error) {
	setting := strings.HasPrefix(f.Legacy, "settings.")
	switch f.Kind {
	case "version":
		if value != 2 {
			return nil, errors.New("expected version 2")
		}
	case "string", "duration":
		s, ok := value.(string)
		if !ok {
			return nil, errors.New("expected a string")
		}
		if f.Kind == "duration" {
			d, err := time.ParseDuration(s)
			if err != nil || d < 0 {
				return nil, errors.New("expected a non-negative duration such as 1m")
			}
		}
		if len(f.Enum) > 0 && !slices.Contains(f.Enum, s) {
			return nil, fmt.Errorf("expected one of %s", strings.Join(f.Enum, ", "))
		}
	case "bool":
		if _, ok := value.(bool); !ok {
			return nil, errors.New("expected true or false")
		}
	case "int", "bytes":
		if f.Kind == "bytes" {
			n, err := parseSize(value)
			if err != nil {
				return nil, err
			}
			value = n
		}
		n, ok := value.(int)
		if !ok || n < f.Min {
			return nil, fmt.Errorf("expected an integer >= %d", f.Min)
		}
		if f.Max != 0 && n > f.Max {
			return nil, fmt.Errorf("expected at most %d", f.Max)
		}
	case "number":
		switch n := value.(type) {
		case int:
			if n >= 0 {
				return n, nil
			}
		case float64:
			if n >= 0 && !math.IsInf(n, 0) {
				return n, nil
			}
		}
		return nil, errors.New("expected a non-negative number")
	case "list":
		items, ok := value.([]any)
		if !ok {
			return nil, errors.New("expected a list of strings")
		}
		parts := make([]string, 0, len(items))
		for _, v := range items {
			s, ok := v.(string)
			if !ok || strings.TrimSpace(s) == "" || setting && (strings.Contains(s, ",") || strings.TrimSpace(s) != s || ref.MatchString(s) || strings.HasPrefix(s, "file:")) {
				return nil, errors.New("expected non-empty individual strings, without comma-separated settings or references")
			}
			if len(f.Enum) > 0 && !slices.Contains(f.Enum, s) {
				return nil, fmt.Errorf("expected list entries from %s", strings.Join(f.Enum, ", "))
			}
			parts = append(parts, s)
		}
		if setting {
			return strings.Join(parts, ","), nil
		}
	default:
		return nil, errors.New("unsupported field type")
	}
	if setting {
		return fmt.Sprint(value), nil
	}
	return value, nil
}

func (f Field) fromLegacy(value any) (any, error) {
	if !strings.HasPrefix(f.Legacy, "settings.") {
		if f.Kind == "bytes" {
			if n, ok := value.(int); ok {
				return fmt.Sprintf("%dB", n), nil
			}
		}
		return value, nil
	}
	s := fmt.Sprint(value)
	switch f.Kind {
	case "list":
		if s == "" {
			return []string{}, nil
		}
		parts := strings.Split(s, ",")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		return parts, nil
	case "int", "bytes":
		n, err := strconv.Atoi(s)
		if err != nil {
			return nil, errors.New("expected a decimal integer")
		}
		if f.Kind == "bytes" {
			return fmt.Sprintf("%dB", n), nil
		}
		return n, nil
	case "bool":
		b, err := strconv.ParseBool(s)
		if err != nil {
			return nil, errors.New("expected a boolean")
		}
		return b, nil
	default:
		return s, nil
	}
}
