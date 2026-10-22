package creative

import (
	"strings"
	"testing"
	"xstudio/internal/core"
)

func TestAccessoryShotsFreezePartPlacementAndDistinctFraming(t *testing.T) {
	for style, want := range map[string]string{"耳钉": "tight ear detail", "项链": "necklace detail", "手链": "bracelet detail", "戒指": "ring detail", "发卡": "hair accessory and its attachment"} {
		t.Run(style, func(t *testing.T) {
			p := core.Product{Info: core.Object{"style": style}}
			tpl := testTemplate("model")
			tpl.Key, tpl.Slot, tpl.Wear = "detail_wear", "d4", &Wear{BodyPart: "auto", Framing: "half_body", Slot: "female_main"}
			items := []Item{{TemplateKey: tpl.Key, Slot: tpl.Slot, Seq: 1, ProductMode: "model", TemplateSnapshot: tpl}, {TemplateKey: tpl.Key, Slot: tpl.Slot, Seq: 2, ProductMode: "model", TemplateSnapshot: tpl}}
			preparePhotography(p, items)
			before, beforePlacement := shotPrompt(items[1]), itemPlacement(items[1], p)
			if !strings.Contains(before, want) || shotPrompt(items[0]) == before {
				t.Fatal("missing distinct framing", items)
			}
			if style == "发卡" && (!strings.Contains(shotPrompt(items[0]), "rear three-quarter") || strings.Contains(shotPrompt(items[0]), "complete face, both eyes")) {
				t.Fatal("rear clip forced to front", shotPrompt(items[0]))
			}
			p.Info["style"] = "项链"
			if shotPrompt(items[1]) != before || itemPlacement(items[1], p) != beforePlacement {
				t.Fatal("queued requirements changed with product")
			}
			if tpl.Wear.Framing != "half_body" {
				t.Fatal("shared template mutated")
			}
		})
	}
}

func TestDetailOrderAndExportKeepHistoricalSets(t *testing.T) {
	for _, frozen := range []bool{false, true} {
		items := []Item{}
		for _, slot := range []string{"d1", "d2", "d3", "d4", "d5", "d6", "d7", "d8", "d9"} {
			items = append(items, Item{Slot: slot, Seq: 1})
		}
		if frozen {
			preparePhotography(core.Product{}, items)
		}
		sortItems(items)
		order := []string{}
		for _, item := range items {
			order = append(order, item.Slot)
		}
		want := "d1,d2,d3,d4,d5,d6,d7,d8,d9"
		if frozen {
			want = "d1,d6,d4,d3,d5,d2,d7,d8,d9"
		}
		if strings.Join(order, ",") != want {
			t.Fatal(frozen, order)
		}
		for index, item := range items {
			path := exportPath(item, ExportSize{}, core.Product{}, 750, 1000)
			if frozen && item.Slot == "d6" && !strings.HasSuffix(path, "/02.jpg") {
				t.Fatal(index, path)
			}
			if !frozen && item.Slot == "d6" && !strings.HasSuffix(path, "/06.jpg") {
				t.Fatal(path)
			}
		}
	}
}
