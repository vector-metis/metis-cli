package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreviewOpenAPICommandJSON(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "openapi.yaml")
	document := []byte("openapi: 3.0.3\ninfo:\n  title: Demo\n  version: '1'\nservers:\n  - url: https://api.example.test\npaths:\n  /health:\n    get:\n      operationId: health\n      responses:\n        '200':\n          description: ok\n")
	if err := os.WriteFile(filename, document, 0o600); err != nil {
		t.Fatal(err)
	}
	command := NewCommand("test")
	output := new(bytes.Buffer)
	command.SetOut(output)
	command.SetArgs([]string{"preview-openapi", filename, "--json"})
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), `"toolsSha256"`) || !strings.Contains(output.String(), `"name": "health"`) {
		t.Fatalf("output = %s", output.String())
	}
}
