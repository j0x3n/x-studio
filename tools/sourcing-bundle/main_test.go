package main

import (
	"os"
	"testing"

	"xstudio/internal/modules/sourcing"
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

func TestInferLegacyCreatedAt(t *testing.T) {
	items := []sourcing.Item{
		{Slot: "E1", UpdatedAt: "2026-12-22T14:27:46+08:00", CreatedAt: "2026-12-22T14:27:46+08:00"},
		{Slot: "B1", UpdatedAt: "2026-12-21T19:59:49+08:00", CreatedAt: "2026-12-21T19:59:49+08:00"},
		{Slot: "ELIM-R5-119", UpdatedAt: "2026-12-21T19:59:49+08:00", CreatedAt: "2026-12-21T19:59:49+08:00"},
		{Slot: "N1", UpdatedAt: "2026-12-18T10:00:00+08:00", CreatedAt: "2026-12-18T10:00:00+08:00"},
	}
	media := []rawMediaRow{
		{slot: "E1", createdAt: "2026-12-20T12:00:00+08:00"},
		{slot: "E1", createdAt: "2026-12-19T21:53:04+08:00"},
		{slot: "B1", createdAt: "2026-12-20T15:00:00+08:00"},
	}
	links := []sourcing.BundleLink{
		{Slot: "B1", CreatedAt: "2026-12-19T22:00:00+08:00"},
	}
	notes := []sourcing.BundleNote{
		{Slot: "E1", CreatedAt: "2026-12-21T08:00:00+08:00"},
	}
	inferLegacyCreatedAt(items, media, links, notes, "2026-12-19T21:53:04+08:00")

	if items[0].CreatedAt != "2026-12-19T21:53:04+08:00" {
		t.Fatalf("E1 expected earliest media 2026-12-19, got %s", items[0].CreatedAt)
	}
	if items[1].CreatedAt != "2026-12-19T22:00:00+08:00" {
		t.Fatalf("B1 expected earliest link 2026-12-19, got %s", items[1].CreatedAt)
	}
	if items[2].CreatedAt != "2026-12-19T21:53:04+08:00" {
		t.Fatalf("ELIM-R5-119 expected settings fallback 2026-12-19, got %s", items[2].CreatedAt)
	}
	if items[3].CreatedAt != "2026-12-18T10:00:00+08:00" {
		t.Fatalf("N1 should keep earlier updated_at 2026-12-18, got %s", items[3].CreatedAt)
	}
}
