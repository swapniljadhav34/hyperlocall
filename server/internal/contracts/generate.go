package contracts

// Generate builds the frozen contract files from the server's source.

import (
	"fmt"
	"path/filepath"
)

// Files are the generated contract files, by name.
type Files map[string][]byte

// Generate reads the server at root (the directory holding internal/) and returns
// openapi.yaml and sdui_schema.json, plus warnings about routes it could not fully read.
func Generate(root string) (Files, []string, error) {
	src, err := load(filepath.Clean(root))
	if err != nil {
		return nil, nil, err
	}
	sch := newSchemas(src)
	rs, warnings := src.routes(sch)
	if len(rs) == 0 {
		return nil, warnings, fmt.Errorf("contracts: no routes found under %s", root)
	}
	for _, r := range rs {
		if r.Unresolved {
			warnings = append(warnings, fmt.Sprintf("handler not resolved: %s %s (%s)", r.Method, r.Path, r.Source))
		}
	}
	sdui, err := sduiSchema(src)
	if err != nil {
		return nil, warnings, err
	}
	return Files{
		"openapi.yaml":     yamlDoc(buildOpenAPI(rs, sch)),
		"sdui_schema.json": sdui,
	}, warnings, nil
}
