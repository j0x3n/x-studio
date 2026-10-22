package media

import "testing"

func TestWearTypesOnlyFromExplicitAccessoryStyle(t *testing.T) {
	for style, want := range map[string]string{"单珠耳钉": "earring", "Pearl earrings": "earring", "珍珠项链": "necklace", "吊坠": "necklace", "手链": "bracelet", "水晶手串": "bracelet", "开口戒指": "ring", "gold rings": "ring", "珍珠发卡": "hair_accessory", "后脑抓夹": "hair_accessory", "法式发簪": "hair_accessory", "hair clip": "hair_accessory", "headband": "hair_accessory", "spring": "", "珍珠": "", "钥匙扣": "", "": ""} {
		if got := WearType(style); got != want {
			t.Errorf("%q: got %q want %q", style, got, want)
		}
	}
}
