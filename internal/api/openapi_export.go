package api

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// ExportOpenAPI30 builds the CTX Hub Huma router in memory without external
// dependencies and downgrades its OpenAPI 3.1 schema to deterministic OpenAPI 3.0.3 JSON.
func ExportOpenAPI30(version string) ([]byte, error) {
	v := firstNonEmpty(version, "0.1.0")
	_, humaAPI := NewRouter(Dependencies{Version: v})
	raw, err := humaAPI.OpenAPI().Downgrade()
	if err != nil {
		return nil, fmt.Errorf("downgrade openapi 3.1 to 3.0.3: %w", err)
	}
	var formatted bytes.Buffer
	if err := json.Indent(&formatted, raw, "", "  "); err != nil {
		return nil, fmt.Errorf("format openapi json: %w", err)
	}
	formatted.WriteByte('\n')
	return formatted.Bytes(), nil
}
