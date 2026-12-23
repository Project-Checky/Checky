package code

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"regexp"
	"strings"
)

// compilerOptions are the parts of a tsconfig file that decide where an import leads.
type compilerOptions struct {
	baseURL *string
	paths   []pathMapping // in the order of the file
}

type pathMapping struct {
	pattern string
	targets []string
}

// lenientJSON reads what other tools accept in a file a human wrote: of a name that is stated twice the last one counts.
var lenientJSON = json.JoinOptions(jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))

// parseTSConfig returns the compilerOptions of a tsconfig file, or an error when the file is not JSON.
func parseTSConfig(text string) (compilerOptions, error) {
	var file struct {
		CompilerOptions jsontext.Value `json:"compilerOptions"`
	}
	if err := json.Unmarshal([]byte(stripJSONComments(text)), &file, lenientJSON); err != nil {
		return compilerOptions{}, err
	}
	if file.CompilerOptions.Kind() != jsontext.KindBeginObject {
		return compilerOptions{}, nil
	}
	var stated struct {
		BaseURL *string        `json:"baseUrl"`
		Paths   jsontext.Value `json:"paths"`
	}
	if err := json.Unmarshal(file.CompilerOptions, &stated, lenientJSON); err != nil {
		return compilerOptions{}, fmt.Errorf("compilerOptions: %w", err)
	}
	options := compilerOptions{baseURL: stated.BaseURL}
	if stated.Paths.Kind() != jsontext.KindBeginObject {
		return options, nil
	}
	var err error
	if options.paths, err = readPathMappings(stated.Paths); err != nil {
		return compilerOptions{}, fmt.Errorf("compilerOptions.paths: %w", err)
	}
	return options, nil
}

// readPathMappings keeps the order of the file, which decides between two patterns with the same prefix.
func readPathMappings(object jsontext.Value) ([]pathMapping, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(object), lenientJSON)
	if _, err := dec.ReadToken(); err != nil {
		return nil, err
	}
	var paths []pathMapping
	for dec.PeekKind() != jsontext.KindEndObject {
		name, err := dec.ReadToken()
		if err != nil {
			return nil, err
		}
		mapping := pathMapping{pattern: name.String()}
		if err := json.UnmarshalDecode(dec, &mapping.targets); err != nil {
			return nil, err
		}
		paths = append(paths, mapping)
	}
	return paths, nil
}

var trailingComma = regexp.MustCompile(`,([\s\v\x{1c}-\x{1f}\x{85}\p{Z}]*[}\]])`)

// stripJSONComments removes "//" and "/* */" comments and trailing commas, which tsconfig files allow.
func stripJSONComments(text string) string {
	var out strings.Builder
	for i := 0; i < len(text); {
		rest := text[i:]
		length := 1
		switch {
		case rest[0] == '"':
			length = stringLength(rest)
		case strings.HasPrefix(rest, "//"):
			i += lengthBefore(rest, "\n")
			continue
		case strings.HasPrefix(rest, "/*"):
			i += 2 + min(lengthBefore(rest[2:], "*/")+2, len(rest)-2)
			continue
		}
		out.WriteString(rest[:length])
		i += length
	}
	return trailingComma.ReplaceAllString(out.String(), "${1}")
}

// lengthBefore returns the length of text up to end, or all of it.
func lengthBefore(text, end string) int {
	if at := strings.Index(text, end); at >= 0 {
		return at
	}
	return len(text)
}

// stringLength returns the length of the JSON string text starts with, or of all text when the string does not end.
func stringLength(text string) int {
	for i := 1; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case '"':
			return i + 1
		}
	}
	return len(text)
}
