package core

// DetailLayouts 是 AI 无字图的文字版式，不依赖已移除的整页 HTML 模板文件。
func (a *Core) DetailLayouts() ([]DetailTemplate, string) {
	list := []DetailTemplate{
		{Key: "navy", Name: "深蓝烫金", Fit: "深蓝底与金色文字", IsDefault: true},
		{Key: "cream", Name: "奶油留白", Fit: "浅米底与暖灰文字"},
		{Key: "editorial", Name: "杂志编辑", Fit: "白底与黑色文字"},
		{Key: "blush", Name: "柔粉礼物", Fit: "浅粉底与柔和配色"},
		{Key: "oriental", Name: "新中式红", Fit: "米色底与红色点缀"},
	}
	for i := range list {
		list[i].Categories = []string{}
		list[i].Optional = Object{}
	}
	return list, "navy"
}
