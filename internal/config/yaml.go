package config

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"os"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Project-Checky/Checky/internal/canon"
)

// ReadYAML decodes a YAML file into a T with json tags. A field the file does not name keeps the value of defaults,
// and a field T does not have is ignored.
func ReadYAML[T any](path string, defaults T) (T, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return defaults, fmt.Errorf("read the configuration: %w", err)
	}
	fields, err := parseYAML(data)
	if err != nil {
		return defaults, fmt.Errorf("read %s: %w", path, err)
	}
	out, err := decode(fields, defaults)
	if err != nil {
		return defaults, fmt.Errorf("read %s: %w", path, err)
	}
	return out, nil
}

// parseYAML reads a document that is a mapping. An empty document is an empty one.
func parseYAML(data []byte) (map[string]any, error) {
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return nil, err
	}
	settle(&document)
	fields := map[string]any{}
	if document.IsZero() {
		return fields, nil
	}
	if err := document.Decode(&fields); err != nil {
		return nil, err
	}
	return fields, nil
}

// settle gives every value of the tree the type it has in JSON. The library keeps yes, no, on and off as text
// unless the target is a bool, but the types of rules and questions are known only later. A date stays the text it is.
func settle(node *yaml.Node) {
	if node.Kind == yaml.MappingNode {
		for i := 0; i < len(node.Content); i += 2 {
			if key := node.Content[i]; key.Kind == yaml.ScalarNode && key.Tag != "!!merge" {
				key.Tag = "!!str" // a JSON object has only text keys
			}
			settle(node.Content[i+1])
		}
		return
	}
	for _, child := range node.Content {
		settle(child)
	}
	if node.Kind != yaml.ScalarNode {
		return
	}
	switch {
	case node.Tag == "!!timestamp":
		node.Tag = "!!str"
	case node.Tag == "!!str" && node.Style == 0:
		switch node.Value {
		case "yes", "Yes", "YES", "on", "On", "ON":
			node.Tag, node.Value = "!!bool", "true"
		case "no", "No", "NO", "off", "Off", "OFF":
			node.Tag, node.Value = "!!bool", "false"
		}
	}
}

// decode reads parsed YAML into a T, over the defaults. A key without a value counts as not stated.
func decode[T any](fields map[string]any, defaults T) (T, error) {
	stated := make(map[string]any, len(fields))
	for key, value := range fields {
		if value != nil {
			stated[key] = value
		}
	}
	text, err := canon.Marshal(stated)
	if err != nil {
		return defaults, err
	}
	out := defaults
	if err := json.Unmarshal(text, &out); err != nil {
		return defaults, err
	}
	return out, nil
}

// objects checks that every entry of a list is an object. Its fields are checked by the kind of note it becomes.
func objects(key string, values []jsontext.Value) error {
	for i, value := range values {
		if value.Kind() != jsontext.KindBeginObject {
			return fmt.Errorf("%s[%d]: %s is not a mapping", key, i, strings.TrimSpace(string(value)))
		}
	}
	return nil
}
