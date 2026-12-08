package aip

import (
	"encoding/json"
	"strings"
)

// ParseReadMask splits a read_mask value into dotted field paths. An empty mask
// means "everything".
func ParseReadMask(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

// ApplyReadMask filters a JSON-marshalled resource down to the masked fields,
// preserving the order of the original document. Mask entries may be nested
// paths such as "balance.minorUnits".
func ApplyReadMask(data []byte, mask []string) ([]byte, error) {
	if len(mask) == 0 {
		return data, nil
	}
	var doc any
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	obj, ok := doc.(map[string]any)
	if !ok {
		return data, nil
	}
	tree := maskTree(mask)
	filtered, _ := filterNode(obj, tree).(map[string]any)
	if filtered == nil {
		filtered = map[string]any{}
	}
	return json.Marshal(filtered)
}

// maskNode is a trie of field paths; a nil value marks a fully selected leaf.
type maskNode map[string]maskNode

func maskTree(mask []string) maskNode {
	root := maskNode{}
	for _, path := range mask {
		node := root
		parts := strings.Split(path, ".")
		for i, p := range parts {
			if i == len(parts)-1 {
				node[p] = nil
				break
			}
			child, ok := node[p]
			if !ok || child == nil {
				child = maskNode{}
				node[p] = child
			}
			node = child
		}
	}
	return root
}

func filterNode(value any, tree maskNode) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(tree))
		for key, child := range tree {
			got, ok := v[key]
			if !ok {
				continue
			}
			if child == nil {
				out[key] = got
				continue
			}
			out[key] = filterNode(got, child)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = filterNode(item, tree)
		}
		return out
	default:
		return value
	}
}
