package creative

import (
	"testing"
	"xstudio/internal/core"
)

func TestDetailLayoutsDoNotDependOnHTMLTemplates(t *testing.T) {
	f := newFixture(t)
	f.c.Cfg.TemplateDir = t.TempDir()
	result := f.request(t, "GET", "/api/creative/detail-layouts", nil, 200)
	items := result["items"].([]any)
	if len(items) != 5 || result["default"] != "navy" {
		t.Fatal(result)
	}
	seen := map[string]bool{}
	for _, item := range items {
		layout := item.(core.Object)
		seen[layout["key"].(string)] = true
		if layout["file"] != "" || layout["thumb_url"] != "" {
			t.Fatal("layout exposes old HTML file", layout)
		}
	}
	for key := range detailLayouts {
		if !seen[key] {
			t.Fatal("missing supported layout", key)
		}
	}
}
