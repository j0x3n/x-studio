package creative

import (
	"bytes"
	"encoding/base64"
	"html/template"
	"image"
)

var heroMarkup = template.Must(template.New("hero").Parse(`<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'"><style>
*{box-sizing:border-box}html,body{margin:0;width:{{.Width}}px;font-family:"Noto Serif CJK SC","Songti SC","Noto Sans CJK SC","Microsoft YaHei",sans-serif}
#page{position:relative;width:{{.Width}}px;height:{{.Height}}px;overflow:hidden}.photo{display:block;width:100%;height:100%}
.labels-row{position:absolute;left:{{.Left}}px;top:{{.Top}}px;width:{{.LabelWidth}}px;display:flex;justify-content:center}
.labels{display:inline-flex;align-items:center;justify-content:center;gap:14px;max-width:100%;padding:8px 24px;color:#F6F0E6;background:rgba(24,21,19,.78);border:1px solid rgba(216,195,165,.42);border-radius:999px;box-shadow:0 4px 16px rgba(0,0,0,.22)}
.label{font-size:{{.Font}}px;font-weight:500;line-height:1.25;white-space:nowrap;padding:0 2px}.label+.label{font-size:{{.SmallFont}}px;font-weight:400;color:#D5CBBF;border-left:1px solid rgba(216,195,165,.35);padding-left:14px}
</style><div id="page"><img class="photo" src="{{.Image}}"><div class="labels-row"><div class="labels">{{range .Texts}}<span class="label" data-key="{{.Key}}">{{.Text}}</span>{{end}}</div></div></div></html>`))

// 文字本地叠加于方图与竖图共同的安全区，不让生图模型写字。
func heroHTML(item Item, base *image.NRGBA) (string, error) {
	data, err := pngBytes(base)
	if err != nil {
		return "", err
	}
	width, height := base.Rect.Dx(), base.Rect.Dy()
	safe := cropFor(base.Rect, 1, 1)
	var out bytes.Buffer
	err = heroMarkup.Execute(&out, struct {
		Width, Height, Left, Top, LabelWidth, Font, SmallFont int
		Image                                                 template.URL
		Texts                                                 []ExpectedText
	}{width, height, width * 8 / 100, safe.Min.Y + safe.Dy()*89/100, width * 84 / 100, max(18, width*24/1024), max(15, width*19/1024), template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(data)), item.Texts})
	return out.String(), err
}
