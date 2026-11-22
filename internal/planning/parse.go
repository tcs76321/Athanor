package planning

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Parse extracts plan candidates from a model response. Models sometimes emit
// more than one top-level value — two arrays, concatenated objects, or a
// wrapped object followed by another array — which a single json.Unmarshal
// rejects with "invalid character ',' after top-level value". The parser
// scans complete top-level JSON values, parses each one, and merges the
// candidates. A truncated final array is salvaged for its complete objects.
func Parse(raw string) ([]Candidate, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(s, "```")
	s = strings.TrimSpace(s)
	var out []Candidate
	for _, value := range topLevelValues(s) {
		out = append(out, parsePlanValue(value)...)
	}
	if len(out) == 0 {
		// Compatibility fallback for a response whose outer syntax is too
		// damaged for the scanner: keep the old bounded extraction, but only
		// as a last resort.
		if start := strings.Index(s, "["); start >= 0 {
			if end := strings.LastIndex(s, "]"); end > start {
				var arr []Candidate
				if err := json.Unmarshal([]byte(s[start:end+1]), &arr); err == nil && len(arr) > 0 {
					out = append(out, arr...)
				}
			}
			if len(out) == 0 {
				out = append(out, parseSequence(s[start:])...)
			}
		}
		if len(out) == 0 {
			if start := strings.Index(s, "{"); start >= 0 {
				out = append(out, parsePlanValue(s[start:])...)
			}
		}
	}
	out = Dedupe(out)
	if len(out) == 0 {
		return nil, fmt.Errorf("planning: response contains no complete plan objects")
	}
	return out, nil
}

// topLevelValues scans complete top-level JSON arrays/objects. It skips prose,
// commas, and separators between values; a truncated final value is returned
// as the remainder so the caller can salvage its complete objects.
func topLevelValues(s string) []string {
	var out []string
	for i := 0; i < len(s); {
		for i < len(s) {
			switch s[i] {
			case ' ', '\t', '\n', '\r', ',', ';':
				i++
				continue
			}
			break
		}
		if i >= len(s) {
			break
		}
		if s[i] != '[' && s[i] != '{' {
			// Prose: advance to the next plausible JSON value.
			for i < len(s) && s[i] != '[' && s[i] != '{' {
				i++
			}
			continue
		}
		start := i
		depth := 0
		inString := false
		escaped := false
		closed := false
		for ; i < len(s); i++ {
			c := s[i]
			if inString {
				if escaped {
					escaped = false
					continue
				}
				if c == '\\' {
					escaped = true
					continue
				}
				if c == '"' {
					inString = false
				}
				continue
			}
			switch c {
			case '"':
				inString = true
			case '[', '{':
				depth++
			case ']', '}':
				depth--
				if depth == 0 {
					i++
					closed = true
				}
			}
			if closed {
				break
			}
		}
		if closed {
			out = append(out, s[start:i])
			continue
		}
		// A truncated tail: keep it for salvage, then stop.
		out = append(out, s[start:])
		break
	}
	return out
}

// parsePlanValue parses one top-level value as an array of candidates, a
// wrapped {plans|[...]} object, or a single candidate object.
func parsePlanValue(raw string) []Candidate {
	t := strings.TrimSpace(raw)
	if t == "" {
		return nil
	}
	switch t[0] {
	case '[':
		var arr []Candidate
		if err := json.Unmarshal([]byte(t), &arr); err == nil {
			return arr
		}
		// A truncated or trailing-comma array: scan its complete object
		// values directly rather than relying on one Decode pass, which stops
		// at the comma before the next object.
		inner := strings.TrimSpace(strings.TrimPrefix(t, "["))
		inner = strings.TrimSuffix(inner, "]")
		var out []Candidate
		for _, value := range topLevelValues(inner) {
			out = append(out, parsePlanValue(value)...)
		}
		if len(out) > 0 {
			return out
		}
		return parseSequence(inner)
	case '{':
		var wrapped struct {
			Plans      []Candidate `json:"plans"`
			Candidates []Candidate `json:"candidates"`
		}
		if err := json.Unmarshal([]byte(t), &wrapped); err == nil {
			if len(wrapped.Plans) > 0 {
				return wrapped.Plans
			}
			if len(wrapped.Candidates) > 0 {
				return wrapped.Candidates
			}
		}
		var c Candidate
		if err := json.Unmarshal([]byte(t), &c); err == nil && strings.TrimSpace(c.Title) != "" {
			return []Candidate{c}
		}
	}
	return nil
}

// ParseSeeds extracts the three seed objects from a response. It accepts an
// array, concatenated objects, a {"seeds":[...]} wrapper, or a truncated tail.
func ParseSeeds(raw string) ([]Seed, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(s, "```")
	s = strings.TrimSpace(s)
	var out []Seed
	for _, value := range topLevelValues(s) {
		out = append(out, parseSeedValue(value)...)
	}
	if len(out) == 0 {
		if start := strings.Index(s, "["); start >= 0 {
			var arr []Seed
			if err := json.Unmarshal([]byte(s[start:]), &arr); err == nil {
				out = append(out, arr...)
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("planning: response contains no complete plan seeds")
	}
	return out, nil
}

func parseSeedValue(raw string) []Seed {
	t := strings.TrimSpace(raw)
	if t == "" {
		return nil
	}
	switch t[0] {
	case '[':
		var arr []Seed
		if err := json.Unmarshal([]byte(t), &arr); err == nil {
			return arr
		}
		inner := strings.TrimSpace(strings.TrimPrefix(t, "["))
		inner = strings.TrimSuffix(inner, "]")
		var out []Seed
		for _, value := range topLevelValues(inner) {
			out = append(out, parseSeedValue(value)...)
		}
		return out
	case '{':
		var wrapped struct {
			Seeds []Seed `json:"seeds"`
		}
		if err := json.Unmarshal([]byte(t), &wrapped); err == nil && len(wrapped.Seeds) > 0 {
			return wrapped.Seeds
		}
		var seed Seed
		if err := json.Unmarshal([]byte(t), &seed); err == nil && strings.TrimSpace(seed.Title) != "" {
			return []Seed{seed}
		}
	}
	return nil
}

// ParseOne extracts exactly one expanded plan object/array element.
func ParseOne(raw string) (Candidate, error) {
	candidates, err := Parse(raw)
	if err != nil {
		return Candidate{}, err
	}
	if len(candidates) != 1 {
		return Candidate{}, fmt.Errorf("planning: expected exactly one expanded plan, got %d", len(candidates))
	}
	return candidates[0], nil
}

// Dedupe removes duplicate plan titles, keeping the first occurrence.
func Dedupe(candidates []Candidate) []Candidate {
	seen := map[string]bool{}
	out := make([]Candidate, 0, len(candidates))
	for _, c := range candidates {
		key := strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(c.Title)), " "))
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, c)
	}
	return out
}

// parseSequence decodes concatenated candidate objects from a fragment. It is
// used for a truncated array and for a model that emits objects without the
// enclosing brackets.
func parseSequence(s string) []Candidate {
	dec := json.NewDecoder(strings.NewReader(s))
	var out []Candidate
	for {
		var c Candidate
		if err := dec.Decode(&c); err != nil {
			break
		}
		if strings.TrimSpace(c.Title) != "" {
			out = append(out, c)
		}
	}
	return out
}
