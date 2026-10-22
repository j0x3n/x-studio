package media

import (
	"strings"
	"unicode"
)

// WearType 只从已填写款式判断佩戴类别，不从材质品类或照片猜佩戴部位。
func WearType(style string) string {
	style = strings.ToLower(strings.TrimSpace(style))
	for _, group := range []struct {
		kind  string
		words []string
	}{
		{"hair_accessory", []string{"发卡", "发夹", "发簪", "发箍", "发带", "发饰", "头饰", "抓夹", "边夹", "barrette", "hair clip", "hairclip", "hairpin", "headband", "hair accessory"}},
		{"necklace", []string{"项链", "颈链", "锁骨链", "吊坠", "necklace", "pendant", "choker"}},
		{"earring", []string{"耳", "earring", "ear stud", "ear cuff"}},
		{"bracelet", []string{"手链", "手串", "手镯", "手环", "腕饰", "bracelet", "bangle"}},
		{"ring", []string{"戒", "ring"}},
	} {
		for _, word := range group.words {
			if matchesWearWord(style, word) {
				return group.kind
			}
		}
	}
	return ""
}

func matchesWearWord(style, word string) bool {
	if word[0] >= 128 { // 中文款式名可直接作为复合词的一部分。
		return strings.Contains(style, word)
	}
	// 英文只匹配完整词组，避免 spring / earring 被识别成 ring。
	tokens := strings.FieldsFunc(style, func(r rune) bool { return !unicode.IsLetter(r) })
	normalized := " " + strings.Join(tokens, " ") + " "
	return strings.Contains(normalized, " "+word+" ") || strings.Contains(normalized, " "+word+"s ")
}

func WearBodyPart(kind string) string {
	return map[string]string{"necklace": "neck", "earring": "ear", "bracelet": "wrist", "ring": "hand", "hair_accessory": "head"}[kind]
}
