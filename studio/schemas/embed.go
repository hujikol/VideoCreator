package schemas

import (
	"embed"
	"fmt"
)

//go:embed *.json
var FS embed.FS

// Read returns the embedded JSON schema content by filename.
func Read(name string) ([]byte, error) {
	b, err := FS.ReadFile(name)
	if err != nil {
		return nil, fmt.Errorf("read embedded schema %q: %w", name, err)
	}
	return b, nil
}
