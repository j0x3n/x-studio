package main

import (
	"os"
	"testing"
)

func TestParseSourcesYAMLReal(t *testing.T) {
	yamlPath := `d:\02-ecommerce\research\jewelry\pearl_selection\config\sources_cjk.yaml`
	if _, err := os.Stat(yamlPath); err != nil {
		t.Skip("sources_cjk.yaml 不存在，跳过")
	}
	targets, blacklist, err := parseSourcesYAML(yamlPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 6 {
		t.Fatalf("expected 6 categories, got %d: %+v", len(targets), targets)
	}
	if targets["耳饰"] != 0.24 || targets["耳骨夹"] != 0.12 || targets["胸针"] != 0.08 {
		t.Fatalf("unexpected targets: %+v", targets)
	}
	if len(blacklist) != 30 {
		t.Fatalf("expected 30 blacklist tokens, got %d: %+v", len(blacklist), blacklist)
	}
}
