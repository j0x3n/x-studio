package creative

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"html/template"
	"image"
	"math"
	"strings"
	"unicode/utf8"
)

var heroLayoutNames = map[string]string{"editorial": "左下留白", "centered": "居中留白", "band": "浅色底栏"}

func validHeroLayout(key string) bool { return heroLayoutNames[key] != "" }

// Version 1 stays reproducible for historical sets. New layouts use a single
// short line, sized for a 180 CSS-pixel shopping thumbnail, not a desktop canvas.
var mobileHeroMarkup = template.Must(template.New("mobile-hero").Parse(`<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'"><style>
*{box-sizing:border-box}html,body{margin:0;width:{{.Width}}px;font-family:"Noto Sans CJK SC","Microsoft YaHei",sans-serif}
#page{position:relative;width:{{.Width}}px;height:{{.Height}}px;overflow:hidden}.photo{display:block;width:100%;height:100%}
.caption{position:absolute;left:{{.Left}}px;top:{{.Top}}px;width:{{.CaptionWidth}}px;height:{{.CaptionHeight}}px;display:flex;align-items:center;padding:0 {{.Padding}}px;background:{{.Paper}};color:{{.Ink}}}
.label{display:block;font-size:{{.Font}}px;font-weight:500;line-height:1.2;letter-spacing:.04em;white-space:nowrap}
.editorial .label{font-family:"Noto Serif CJK SC","Songti SC",serif;font-weight:600;letter-spacing:.1em}.centered{justify-content:center}.band{justify-content:center}
</style><div id="page"><img class="photo" src="{{.Image}}"><div class="caption {{.Style}}">{{range .Texts}}<span class="label" data-key="{{.Key}}">{{.Text}}</span>{{end}}</div></div></html>`))

func validateMobileHeroText(item Item) error {
	if len(item.Texts) != 1 || strings.TrimSpace(item.Texts[0].Text) == "" || utf8.RuneCountInString(item.Texts[0].Text) > 8 || strings.ContainsAny(item.Texts[0].Text, "\r\n\t") {
		return problem(400, "首图文字须为 1–8 个字的单行短句")
	}
	return nil
}

func mobileHeroHTML(item Item, base *image.NRGBA) (string, error) {
	if err := validateMobileHeroText(item); err != nil {
		return "", err
	}
	style := item.TemplateSnapshot.HeroDesign.Layout
	if !validHeroLayout(style) {
		return "", problem(400, "首图排版不正确")
	}
	data, err := pngBytes(base)
	if err != nil {
		return "", err
	}
	w, h := base.Rect.Dx(), base.Rect.Dy()
	safe := cropFor(base.Rect, 1, 1).Intersect(cropFor(base.Rect, 3, 4))
	font := safe.Dx() * 76 / 1024 // Never shrink text to fit a long label.
	// The square view is the widest phone crop, so size type against that width.
	font = max(font, cropFor(base.Rect, 1, 1).Dx()*76/1024)
	left, top, cw, ch, pad := safe.Min.X+safe.Dx()*6/100, safe.Min.Y+safe.Dy()*84/100, safe.Dx()*88/100, safe.Dy()*12/100, safe.Dx()*3/100
	if style != "band" {
		cw = min(safe.Dx()*88/100, (utf8.RuneCountInString(item.Texts[0].Text)+1)*font+pad*2)
	}
	if style == "centered" {
		left = safe.Min.X + (safe.Dx()-cw)/2
	}
	if style == "band" {
		left, cw = safe.Min.X, safe.Dx()
	}
	paper, ink := "#F4F0E9", "#171410"
	// Leave the photograph open when the reserved text area already has enough
	// contrast. Use a neutral backing only for mixed/low-contrast backgrounds.
	if style != "band" {
		area := image.Rect(left, top, left+cw, top+ch).Intersect(base.Rect)
		if heroInkContrast(base, area, 0x17, 0x14, 0x10) >= 4.5 {
			paper = "transparent"
		} else if heroInkContrast(base, area, 0xff, 0xff, 0xff) >= 4.5 {
			paper, ink = "transparent", "#FFFFFF"
		}
	}
	var out bytes.Buffer
	err = mobileHeroMarkup.Execute(&out, struct {
		Width, Height, Left, Top, CaptionWidth, CaptionHeight, Padding, Font int
		Style, Paper, Ink                                                    string
		Image                                                                template.URL
		Texts                                                                []ExpectedText
	}{w, h, left, top, cw, ch, pad, font, style, paper, ink, template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(data)), item.Texts})
	return out.String(), err
}

func heroLuminance(r, g, b uint8) float64 {
	linear := func(v uint8) float64 {
		c := float64(v) / 255
		if c <= .04045 {
			return c / 12.92
		}
		return math.Pow((c+.055)/1.055, 2.4)
	}
	return .2126*linear(r) + .7152*linear(g) + .0722*linear(b)
}

func heroInkContrast(base *image.NRGBA, area image.Rectangle, r, g, b uint8) float64 {
	ink, minimum := heroLuminance(r, g, b), 21.0
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			p := base.NRGBAAt(x, y)
			bg := heroLuminance(p.R, p.G, p.B)
			minimum = min(minimum, (max(ink, bg)+.05)/(min(ink, bg)+.05))
		}
	}
	return minimum
}

var heroMarkup = template.Must(template.New("hero").Parse(`<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'"><style>
*{box-sizing:border-box}html,body{margin:0;width:{{.Width}}px;font-family:"Noto Serif CJK SC","Songti SC","Noto Sans CJK SC","Microsoft YaHei",sans-serif}
#page{position:relative;width:{{.Width}}px;height:{{.Height}}px;overflow:hidden}.photo{display:block;width:100%;height:100%}
.labels-row{position:absolute;left:{{.Left}}px;top:{{.Top}}px;width:{{.LabelWidth}}px;display:flex;justify-content:center}
.labels{display:inline-flex;align-items:center;justify-content:center;gap:14px;max-width:100%;padding:8px 24px;color:#F6F0E6;background:rgba(24,21,19,.78);border:1px solid rgba(216,195,165,.42);border-radius:999px;box-shadow:0 4px 16px rgba(0,0,0,.22)}
.label{font-size:{{.Font}}px;font-weight:500;line-height:1.25;white-space:nowrap;padding:0 2px}.label+.label{font-size:{{.SmallFont}}px;font-weight:400;color:#D5CBBF;border-left:1px solid rgba(216,195,165,.35);padding-left:14px}
</style><div id="page"><img class="photo" src="{{.Image}}"><div class="labels-row"><div class="labels">{{range .Texts}}<span class="label" data-key="{{.Key}}">{{.Text}}</span>{{end}}</div></div></div></html>`))

// 文字本地叠加于方图与竖图共同的安全区，不让生图模型写字。
func heroHTML(item Item, base *image.NRGBA) (string, error) {
	if marketingHero(item) {
		return heroCopyHTML(item, base)
	}
	if item.TemplateSnapshot.HeroDesign.Version >= 2 {
		return mobileHeroHTML(item, base)
	}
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

// Every frozen export crop must retain the entire label at phone-list scale.
func checkHeroMobile(item Item, bounds image.Rectangle, texts []heroTextMetric) (float64, error) {
	minimum := 1000.0
	sizes := append([]ExportSize{{W: 1, H: 1}, {W: 3, H: 4}}, item.TemplateSnapshot.Export...)
	for _, size := range sizes {
		if size.W <= 0 {
			return 0, problem(400, "首图导出尺寸不正确")
		}
		crop := bounds
		if size.H > 0 {
			crop = cropFor(bounds, size.W, size.H)
		}
		for _, text := range texts {
			b := text.Box
			if len(b) != 4 || b[0]*float64(bounds.Dx()) < float64(crop.Min.X)-1 || b[1]*float64(bounds.Dy()) < float64(crop.Min.Y)-1 || (b[0]+b[2])*float64(bounds.Dx()) > float64(crop.Max.X)+1 || (b[1]+b[3])*float64(bounds.Dy()) > float64(crop.Max.Y)+1 {
				return 0, problem(409, "首图文字超出导出裁切范围，请调整排版或比例")
			}
			px := text.Font * 180 / float64(crop.Dx())
			minimum = min(minimum, px)
			if px < 12 {
				return 0, fmt.Errorf("首图文字在手机缩略图中小于 12px，请调整排版")
			}
		}
	}
	return minimum, nil
}

type heroTextMetric struct {
	Key  string    `json:"key"`
	Text string    `json:"text"`
	Box  []float64 `json:"box"`
	Font float64   `json:"font"`
	OK   bool      `json:"ok"`
}
