package validateruntime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

type formatVectorsSpec struct {
	Version    int                       `json:"version"`
	Validators map[string][]formatVector `json:"validators"`
	UTF8Counts []utf8CountVector         `json:"utf8_counts"`
}

type formatVector struct {
	Input string `json:"input"`
	Valid bool   `json:"valid"`
	Note  string `json:"note"`
}

type utf8CountVector struct {
	Input      string `json:"input"`
	CodePoints uint64 `json:"code_points"`
	Bytes      uint64 `json:"bytes"`
	Note       string `json:"note"`
}

func loadFormatVectors(t *testing.T) formatVectorsSpec {
	t.Helper()

	specPath := filepath.Join("..", "runtime", "spec", "format_vectors.json")
	raw, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatalf("read format vectors %s: %v", specPath, err)
	}

	var spec formatVectorsSpec
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatalf("unmarshal format vectors %s: %v", specPath, err)
	}
	if spec.Version != 1 {
		t.Fatalf("unexpected format vectors version: got %d, want 1", spec.Version)
	}

	return spec
}

func formatValidatorDispatch() map[string]func(string) bool {
	return map[string]func(string) bool{
		"address":                  IsAddress,
		"email":                    IsEmail,
		"host_and_port_optional":   func(str string) bool { return IsHostAndPort(str, false) },
		"host_and_port_required":   func(str string) bool { return IsHostAndPort(str, true) },
		"hostname":                 IsHostname,
		"http_header_name_loose":   func(str string) bool { return IsHTTPHeaderName(str, false) },
		"http_header_name_strict":  func(str string) bool { return IsHTTPHeaderName(str, true) },
		"http_header_value_loose":  func(str string) bool { return IsHTTPHeaderValue(str, false) },
		"http_header_value_strict": func(str string) bool { return IsHTTPHeaderValue(str, true) },
		"ip":                       IsIP,
		"ip_prefix":                IsIPPrefix,
		"ip_with_prefixlen":        IsIPWithPrefixLen,
		"ipv4":                     IsIPv4,
		"ipv4_prefix":              IsIPv4Prefix,
		"ipv4_with_prefixlen":      IsIPv4WithPrefixLen,
		"ipv6":                     IsIPv6,
		"ipv6_prefix":              IsIPv6Prefix,
		"ipv6_with_prefixlen":      IsIPv6WithPrefixLen,
		"protobuf_dot_fqn":         IsProtobufDotFQN,
		"protobuf_fqn":             IsProtobufFQN,
		"tuuid":                    IsTUUID,
		"ulid":                     IsULID,
		"uri":                      IsURI,
		"uri_ref":                  IsURIRef,
		"uuid":                     IsUUID,
	}
}

func TestFormatVectorsSpec(t *testing.T) {
	t.Parallel()

	spec := loadFormatVectors(t)
	dispatch := formatValidatorDispatch()

	if len(spec.Validators) != len(dispatch) {
		t.Fatalf("validator count mismatch: spec has %d groups, dispatch has %d", len(spec.Validators), len(dispatch))
	}

	names := make([]string, 0, len(spec.Validators))
	for name := range spec.Validators {
		names = append(names, name)
	}
	slices.Sort(names)

	for _, name := range names {
		vectors := spec.Validators[name]
		fn, ok := dispatch[name]
		if !ok {
			t.Fatalf("spec defines validator %q with no Go runtime binding", name)
		}
		if len(vectors) == 0 {
			t.Fatalf("spec validator %q has zero vectors", name)
		}

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			seen := make(map[string]int, len(vectors))
			var validCount, invalidCount int
			for idx, vec := range vectors {
				if prev, dup := seen[vec.Input]; dup {
					t.Errorf("vector[%d] duplicates vector[%d] input %q in %s", idx, prev, vec.Input, name)
				}
				seen[vec.Input] = idx
				if vec.Note == "" {
					t.Errorf("vector[%d] %s(%q) is missing a descriptive note", idx, name, vec.Input)
				}
				if vec.Valid {
					validCount++
				} else {
					invalidCount++
				}
				got := fn(vec.Input)
				if got != vec.Valid {
					t.Errorf("vector[%d] %s(%q) [%s] = %v, want %v", idx, name, vec.Input, vec.Note, got, vec.Valid)
				}
			}
			if validCount == 0 || invalidCount == 0 {
				t.Errorf("validator %q must include both valid (%d) and invalid (%d) vectors", name, validCount, invalidCount)
			}
		})
	}
}

func TestFormatVectorsIPHelpersParity(t *testing.T) {
	t.Parallel()

	spec := loadFormatVectors(t)

	ipChecks := []struct {
		name string
		fn   func(string) bool
	}{
		{"ip", func(str string) bool { return IsIPVersion(str, 0) }},
		{"ipv4", func(str string) bool { return IsIPVersion(str, 4) }},
		{"ipv6", func(str string) bool { return IsIPVersion(str, 6) }},
		{"ip_prefix", func(str string) bool { return IsIPPrefixCheck(str, 0, true) }},
		{"ipv4_prefix", func(str string) bool { return IsIPPrefixCheck(str, 4, true) }},
		{"ipv6_prefix", func(str string) bool { return IsIPPrefixCheck(str, 6, true) }},
		{"ip_with_prefixlen", func(str string) bool { return IsIPPrefixCheck(str, 0, false) }},
		{"ipv4_with_prefixlen", func(str string) bool { return IsIPPrefixCheck(str, 4, false) }},
		{"ipv6_with_prefixlen", func(str string) bool { return IsIPPrefixCheck(str, 6, false) }},
	}

	for _, chk := range ipChecks {
		t.Run(chk.name, func(t *testing.T) {
			t.Parallel()

			for idx, vec := range spec.Validators[chk.name] {
				if got := chk.fn(vec.Input); got != vec.Valid {
					t.Errorf("vector[%d] helper %s(%q) [%s] = %v, want %v", idx, chk.name, vec.Input, vec.Note, got, vec.Valid)
				}
			}
		})
	}
}

func TestFormatVectorsUTF8Counts(t *testing.T) {
	t.Parallel()

	spec := loadFormatVectors(t)
	if len(spec.UTF8Counts) == 0 {
		t.Fatal("spec utf8_counts is empty")
	}

	seen := make(map[string]int, len(spec.UTF8Counts))
	for idx, vec := range spec.UTF8Counts {
		if prev, dup := seen[vec.Input]; dup {
			t.Errorf("utf8_counts[%d] duplicates utf8_counts[%d] input %q", idx, prev, vec.Input)
		}
		seen[vec.Input] = idx
		if vec.Note == "" {
			t.Errorf("utf8_counts[%d] (%q) is missing a descriptive note", idx, vec.Input)
		}
		if !IsValidUTF8([]byte(vec.Input)) {
			t.Errorf("utf8_counts[%d] (%q) [%s] is not valid UTF-8", idx, vec.Input, vec.Note)
		}
		if gotCP := UTF8Len(vec.Input); gotCP != vec.CodePoints {
			t.Errorf("utf8_counts[%d] UTF8Len(%q) [%s] = %d, want %d", idx, vec.Input, vec.Note, gotCP, vec.CodePoints)
		}
		if gotBytes := uint64(len(vec.Input)); gotBytes != vec.Bytes {
			t.Errorf("utf8_counts[%d] len(%q) [%s] = %d, want %d", idx, vec.Input, vec.Note, gotBytes, vec.Bytes)
		}
	}
}
