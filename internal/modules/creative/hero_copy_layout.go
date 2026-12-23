package creative

import (
	"bytes"
	"encoding/base64"
	"html/template"
	"image"
	"unicode/utf8"
)

var heroCopyMarkup = template.Must(template.New("hero-copy").Parse(`<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'"><style>
*{box-sizing:border-box}
html,body{margin:0;width:{{.Width}}px;font-family:"Noto Sans CJK SC","Microsoft YaHei",sans-serif}
#page{position:relative;width:{{.Width}}px;height:{{.Height}}px;overflow:hidden}
.photo{display:block;width:100%;height:100%}
.copy-row{position:absolute;left:{{.Left}}px;width:max-content;max-width:{{.MaxWidth}}px;display:flex;gap:{{.Gap}}px;white-space:nowrap;line-height:1.18}
.copy-row span{flex:none;font-weight:500}
.copy-row.headline{font-family:"Noto Serif CJK SC","Songti SC",serif;letter-spacing:.06em}
.copy-row.headline span{font-weight:600}
.copy-row.category span{font-weight:400}
.copy-row.facts{width:{{.MaxWidth}}px;justify-content:space-between}
</style><div id="page"><img class="photo" src="{{.Image}}" alt="">{{range .Rows}}
<div class="copy-row {{.Class}}" data-hero-row style="top:{{.Top}}px;font-size:{{.Font}}px;color:{{.Ink}}">
{{$row := .}}{{range .Texts}}<span data-key="{{.Key}}" style="background:{{$row.Paper}}">{{.Text}}</span>{{end}}</div>{{end}}</div>`))

type heroCopyRow struct {
	Class      string
	Top, Font  int
	Ink, Paper string
	Texts      []ExpectedText
}

func heroCopyHTML(item Item, base *image.NRGBA) (string, error) {
	if err := validateHeroCopyTexts(item.Texts); err != nil {
		return "", err
	}
	if item.TemplateSnapshot.HeroDesign.Layout != "editorial" {
		return "", problem(400, "首图营销排版不正确")
	}
	data, err := pngBytes(base)
	if err != nil {
		return "", err
	}
	safe := cropFor(base.Rect, 1, 1).Intersect(cropFor(base.Rect, 3, 4))
	left := safe.Min.X + safe.Dx()*6/100
	maxWidth, gap := safe.Dx()*88/100, safe.Dx()*3/100
	titleFont, bodyFont := safe.Dx()*96/1024, safe.Dx()*76/1024
	rows := []heroCopyRow{{
		Class: "headline", Top: safe.Min.Y + safe.Dy()*6/100, Font: titleFont, Texts: item.Texts[:1],
	}}
	var facts []ExpectedText
	for _, text := range item.Texts[1:] {
		if text.Key == "hero_category" {
			rows = append(rows, heroCopyRow{Class: "category", Top: safe.Min.Y + safe.Dy()*19/100, Font: bodyFont, Texts: []ExpectedText{text}})
		} else {
			facts = append(facts, text)
		}
	}
	if len(facts) > 0 {
		rows = append(rows, heroCopyRow{Class: "facts", Top: safe.Min.Y + safe.Dy()*84/100, Font: bodyFont, Texts: facts})
	}
	for i := range rows {
		row := &rows[i]
		width := gap * (len(row.Texts) - 1)
		for _, text := range row.Texts {
			width += (utf8.RuneCountInString(text.Text) + 1) * row.Font
		}
		if row.Class == "facts" && len(row.Texts) > 1 {
			width = maxWidth
		}
		area := image.Rect(left, row.Top, left+min(maxWidth, width), row.Top+row.Font*12/10).Intersect(base.Rect)
		row.Ink, row.Paper = "#171410", "transparent"
		if heroInkContrast(base, area, 0x17, 0x14, 0x10) < 4.5 {
			if heroInkContrast(base, area, 0xff, 0xff, 0xff) >= 4.5 {
				row.Ink = "#FFFFFF"
			} else {
				row.Paper = "#F4F0E9"
			}
		}
	}
	var out bytes.Buffer
	err = heroCopyMarkup.Execute(&out, struct {
		Width, Height, Left, MaxWidth, Gap int
		Image                              template.URL
		Rows                               []heroCopyRow
	}{base.Rect.Dx(), base.Rect.Dy(), left, maxWidth, gap, template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(data)), rows})
	return out.String(), err
}
