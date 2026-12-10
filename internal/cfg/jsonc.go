package cfg

import (
	"bytes"
	"encoding/json"
)

// ParseJSONC parses JSON with // and /* */ comments and trailing commas.
func ParseJSONC(src []byte) (map[string]any, error) {
	var m map[string]any
	err := json.Unmarshal(stripTrailingCommas(stripComments(src)), &m)
	return m, err
}

// stripComments removes comments outside string literals.
func stripComments(src []byte) []byte {
	var out bytes.Buffer
	n := len(src)
	inStr := false
	for i := 0; i < n; i++ {
		c := src[i]
		if inStr {
			out.WriteByte(c)
			if c == '\\' && i+1 < n {
				i++
				out.WriteByte(src[i])
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		switch {
		case c == '"':
			inStr = true
			out.WriteByte(c)
		case c == '/' && i+1 < n && src[i+1] == '/':
			for i < n && src[i] != '\n' {
				i++
			}
			if i < n {
				out.WriteByte('\n')
			}
		case c == '/' && i+1 < n && src[i+1] == '*':
			i += 2
			for i+1 < n && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			i++ // now on the closing '/'; the loop increment moves past it
		default:
			out.WriteByte(c)
		}
	}
	return out.Bytes()
}

// stripTrailingCommas drops a comma that is directly followed by } or ].
func stripTrailingCommas(src []byte) []byte {
	var out bytes.Buffer
	n := len(src)
	inStr := false
	for i := 0; i < n; i++ {
		c := src[i]
		if inStr {
			out.WriteByte(c)
			if c == '\\' && i+1 < n {
				i++
				out.WriteByte(src[i])
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		if c == '"' {
			inStr = true
		}
		if c == ',' {
			j := i + 1
			for j < n && (src[j] == ' ' || src[j] == '\t' || src[j] == '\n' || src[j] == '\r') {
				j++
			}
			if j < n && (src[j] == '}' || src[j] == ']') {
				continue
			}
		}
		out.WriteByte(c)
	}
	return out.Bytes()
}
