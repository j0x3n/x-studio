package media

import (
	"testing"
	"xstudio/internal/core"
)

func TestViewGroupAndEnhancedEvidence(t *testing.T) {
	for style, want := range map[string]string{"耳钉": "small", "戒指": "small", "吊坠": "small", "未知": "small", "项链": "strand", "手串": "strand", "手镯": "strand", "耳饰配项链": "strand"} {
		if got := ViewGroup(style); got != want {
			t.Fatalf("%s: %s, want %s", style, got, want)
		}
	}
	for _, test := range []struct {
		photo core.Photo
		ai    bool
	}{
		{core.Photo{Source: "original"}, false},
		{core.Photo{Source: "ai_enhanced"}, true},
		{core.Photo{Source: "ai_enhanced", EnhanceCheck: core.Object{"verdict": "fail"}}, true},
		{core.Photo{Source: "ai_enhanced", EnhanceCheck: core.Object{"verdict": "pass"}}, false},
		{core.Photo{Source: "ai_edited", EnhanceCheck: core.Object{"verdict": "pass"}}, true},
		{core.Photo{Source: "ai_generated", EnhanceCheck: core.Object{"verdict": "pass"}}, true},
		{core.Photo{Source: "original", AIEnhanced: true, EnhancedFile: "unverified.png"}, false},
	} {
		if got := AIMade(test.photo); got != test.ai {
			t.Fatalf("%+v: %v", test.photo, got)
		}
	}
	cat := &core.Category{Views: []core.CategoryView{
		{Key: "back", Name: "背面和扣头", Code: "B5", Groups: []string{"small", "strand"}, Hint: "扣头、绳结、背面或固定结构"},
		{Key: "wear", Name: "佩戴实拍", Code: "D1", Groups: []string{"small", "strand"}, Hint: ""},
	}}
	for style, want := range map[string][2]string{
		"手链": {"扣头、调节链、弹力绳结等连接处", "手腕正面或自然抬手佩戴"},
		"项链": {"龙虾扣、延长链、吊坠扣头或背面", "颈部锁骨正面或半身佩戴"},
		"戒指": {"戒托背面、活口调节处或内圈结构", "手指自然佩戴"},
		"发饰": {"夹齿、弹簧夹、发簪背面等固定结构", "发间或脑后实际佩戴效果"},
		"耳钉": {"耳针、耳夹、耳堵或背面结构", "耳部正面、侧脸或半身佩戴"},
	} {
		views := ProductViews(core.Product{Category: cat, Info: core.Object{"style": style}})
		if len(views) != 2 || views[0].Hint != want[0] || views[1].Hint != want[1] {
			t.Fatalf("%s: got %+v, want %v", style, views, want)
		}
	}
}
