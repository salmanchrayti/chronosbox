package schemas_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestPublishedSchemasAreValidDraft202012Documents(t *testing.T) {
	paths := []string{
		"transaction-v1.schema.json",
		"diff-v1.schema.json",
		"conflict-preview-v1.schema.json",
	}
	seenIDs := make(map[string]bool, len(paths))
	for _, name := range paths {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(name))
			if err != nil {
				t.Fatal(err)
			}
			var document struct {
				Schema string `json:"$schema"`
				ID     string `json:"$id"`
				Title  string `json:"title"`
			}
			if err := json.Unmarshal(data, &document); err != nil {
				t.Fatalf("schema is not valid JSON: %v", err)
			}
			if document.Schema != "https://json-schema.org/draft/2020-12/schema" {
				t.Fatalf("schema dialect = %q", document.Schema)
			}
			if document.ID == "" || document.Title == "" {
				t.Fatalf("schema must declare a stable $id and title: %+v", document)
			}
			if seenIDs[document.ID] {
				t.Fatalf("duplicate schema ID %q", document.ID)
			}
			seenIDs[document.ID] = true
		})
	}
}
