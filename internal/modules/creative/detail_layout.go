package creative

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"html/template"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"xstudio/internal/core"
	"xstudio/internal/modules/assets"

	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

// 配色与既有详情版式一致；快照独立保存，后续方案变更只影响新套装。
type DetailLayout struct {
	Key         string              `json:"key"`
	Name        string              `json:"name"`
	Version     int                 `json:"version"`
	Background  string              `json:"background"`
	Ink         string              `json:"ink"`
	Muted       string              `json:"muted"`
	Accent      string              `json:"accent"`
	TextsFrozen bool                `json:"texts_frozen"`
	CopyBlocks  []CopyBlockSnapshot `json:"copy_blocks,omitempty"`
	Variants    []VariantSource     `json:"variants,omitempty"`
}

var detailLayouts = map[string]DetailLayout{
	"navy":      {Key: "navy", Name: "深蓝烫金", Version: 1, Background: "#1A2340", Ink: "#F6F0E6", Muted: "#C9CCD8", Accent: "#C9A465"},
	"cream":     {Key: "cream", Name: "奶油留白", Version: 1, Background: "#F7F3EC", Ink: "#3A3530", Muted: "#776D61", Accent: "#A89276"},
	"editorial": {Key: "editorial", Name: "杂志编辑", Version: 1, Background: "#FFFFFF", Ink: "#111111", Muted: "#6B6B6B", Accent: "#8C2F1B"},
	"blush":     {Key: "blush", Name: "柔粉礼物", Version: 1, Background: "#FBEFEC", Ink: "#6B3F45", Muted: "#8C646B", Accent: "#D98A8A"},
	"oriental":  {Key: "oriental", Name: "新中式红", Version: 1, Background: "#F3EBDD", Ink: "#2B2622", Muted: "#6E645A", Accent: "#A8322A"},
}

type LayoutCheck struct {
	MobileMinFont float64        `json:"mobile_min_font,omitempty"`
	Pass          bool           `json:"pass"`
	Key           string         `json:"key"`
	Name          string         `json:"name"`
	File          string         `json:"file"`
	SHA256        string         `json:"sha256"`
	BaseSHA256    string         `json:"base_sha256"`
	Width         int            `json:"width"`
	Height        int            `json:"height"`
	Texts         []ExpectedText `json:"texts"`
	SourcesSHA256 string         `json:"sources_sha256,omitempty"`
}

func composedDetail(item Item) bool { return item.TemplateSnapshot.DetailLayout != nil }

func (a *Module) prepareDetailLayouts(ctx context.Context, product core.Product, items []Item, params Params) error {
	hasDetail, hasNative := false, false
	for _, item := range items {
		if item.TemplateSnapshot.Kind == "detail" {
			if nativeDetailTemplate(item.TemplateSnapshot) {
				hasNative = true
			} else {
				hasDetail = true
			}
		}
	}
	if !hasDetail && !hasNative {
		return nil
	}
	plan, err := a.EffectivePlan(ctx, product.ID)
	if err != nil {
		return err
	}
	if hasNative {
		if err = a.prepareNativeDetails(ctx, product, plan.Effective, items, params); err != nil {
			return err
		}
	}
	if !hasDetail {
		return nil
	}
	key := plan.Effective.DetailLayout
	if key == "" {
		key, err = a.ShopDetailTemplate(ctx, product.ShopID, product.Category)
		if err != nil {
			return err
		}
	}
	layout, ok := detailLayouts[key]
	if !ok {
		return problem(409, "此详情版式尚不支持无字图排版，请选择深蓝烫金、奶油留白、杂志编辑、柔粉礼物或新中式红")
	}
	for index := range items {
		item := &items[index]
		if item.TemplateSnapshot.Kind != "detail" || nativeDetailTemplate(item.TemplateSnapshot) {
			continue
		}
		copy := layout
		item.TemplateSnapshot.DetailLayout = &copy
		if err = a.preparePackaging(ctx, product, item, plan.Effective.PackagingPropID, params.SelectedTemplates != nil); err != nil {
			if status, ok := err.(*statusError); !ok || status.status != 409 {
				return err
			}
			item.Error = err.Error()
			continue
		}
		if item.TemplateKey == "detail_variants" {
			sources, sourceErr := a.variantSources(product)
			if sourceErr == nil {
				copy.Variants = sources
				item.Texts = variantTexts(sources)
			} else if status, ok := sourceErr.(*statusError); !ok || status.status != 409 {
				return sourceErr
			}
		}
		for index := range item.TemplateSnapshot.Export {
			item.TemplateSnapshot.Export[index].H = 0
		}
		// HTML 随内容增高，不截短款名、参数或正文。
		if _, err = a.prepareItemTexts(item, product, params); err != nil {
			return err
		}
		if err = a.applyCopyBlocks(ctx, product, item, plan.Effective.CopyBlocks, params.SelectedTemplates != nil); err != nil {
			if item.Slot == "d9" && params.SelectedTemplates != nil {
				item.Error = err.Error()
				continue
			}
			return err
		}
		item.TemplateSnapshot.DetailLayout.TextsFrozen = true
	}
	return nil
}

func detailImagePrompt(t Template) string {
	if strings.HasPrefix(t.Key, "workbench_") {
		return t.Prompt
	}
	if t.Source != "file" {
		return t.Prompt
	}
	switch t.Slot {
	case "d1", "d6":
		return "Product photograph of the exact product ({商品}). Scene and light: {场景}. The product is prominent, sharply focused and naturally arranged. Create only the photograph, without any page layout or lettering."
	case "d4":
		return t.Prompt
	case "d3":
		return "Macro product photograph. Preserve the locked source photograph without changing any product detail. No captions, graphic dividers or title strips."
	default:
		return "Product photograph. Preserve the locked source photograph exactly, including all real evidence already visible in it. Do not add measurements, packaging claims, authenticity evidence, typography or page decorations."
	}
}

var detailHTMLTemplate = template.Must(template.New("detail").Parse(`<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'"><style>
*{box-sizing:border-box}html,body{margin:0;padding:0;width:{{.Width}}px;background:{{.Layout.Background}};color:{{.Layout.Ink}};font-family:"Noto Sans CJK SC","Microsoft YaHei",sans-serif}
#page{width:{{.Width}}px;overflow:visible}.photo{display:block;width:100%;height:auto}.copy{padding:64px 72px;display:grid;gap:26px}.only-copy{min-height:640px;align-content:center;padding-top:96px;padding-bottom:96px}
.text{margin:0;white-space:pre-wrap;overflow-wrap:anywhere;line-height:1.8;font-size:30px;font-weight:400;color:{{.Layout.Muted}}}.heading{font-family:"Noto Serif CJK SC","SimSun",serif;color:{{.Layout.Ink}};font-size:46px;line-height:1.4;font-weight:500}.accent{font-size:24px;color:{{.Layout.Accent}};letter-spacing:2px}.params{font-variant-numeric:tabular-nums;border-top:1px solid {{.Layout.Accent}};padding-top:24px;color:{{.Layout.Ink}}}
.hero .heading{font-size:60px}.hero-vertical [data-key="name"]{writing-mode:vertical-rl;max-height:8em;justify-self:start}.hero-album .copy{grid-template-columns:1fr 1fr}.hero-album .heading{grid-column:1/-1}.hero-window .copy{text-align:center}.editorial .heading{font-family:"Noto Sans CJK SC","Microsoft YaHei",sans-serif;font-weight:600}.oriental .heading{letter-spacing:6px}.blush .copy{padding-left:64px;padding-right:64px}
.variants{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:40px 28px;padding:0 64px 64px}.variant{min-width:0;margin:0}.variant img{display:block;width:100%;height:460px;object-fit:contain;background:#fff}.variant .text{padding-top:18px;text-align:center;color:{{.Layout.Ink}}}
</style></head><body>{{define "copy"}}{{if .Texts}}<section class="copy {{if and (not .Image) (not .Variants)}}only-copy{{end}}">{{range .Texts}}<div class="text {{.Class}}" data-key="{{.Key}}">{{.Text}}</div>{{end}}</section>{{end}}{{end}}<main id="page" class="{{.Layout.Key}} {{if .Hero}}hero hero-{{.HeroStyle}}{{end}}">{{if .Header}}{{template "copy" .}}{{end}}{{if .Image}}<img class="photo" src="{{.Image}}" alt="">{{end}}{{if not .Header}}{{template "copy" .}}{{end}}{{if .Variants}}<section class="variants">{{range .Variants}}<figure class="variant"><img src="{{.Image}}" alt=""><figcaption class="text" data-key="{{.Text.Key}}">{{.Text.Text}}</figcaption></figure>{{end}}</section>{{end}}</main></body></html>`))

type detailText struct{ Key, Text, Class string }

func detailHTML(item Item, base *image.NRGBA, panels ...variantPanel) (string, error) {
	layout := item.TemplateSnapshot.DetailLayout
	if layout == nil || layout.Version != 1 {
		return "", fmt.Errorf("详情版式快照不存在或版本不支持")
	}
	width, _ := imageSize(item.TemplateSnapshot.GenSize)
	var source template.URL
	if item.ProductMode != "none" {
		data, err := pngBytes(base)
		if err != nil {
			return "", err
		}
		source = template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(data))
	}
	texts := []detailText{}
	for _, text := range item.Texts {
		if len(panels) > 0 && len(texts) == 2 {
			break
		}
		class := ""
		switch text.Key {
		case "name", "title", "care_title", "service_title", "about_title":
			class = "heading"
		case "name_en", "brand", "tag1", "tag2":
			class = "accent"
		case "params", "size":
			class = "params"
		}
		texts = append(texts, detailText{Key: text.Key, Text: text.Text, Class: class})
	}
	var out bytes.Buffer
	err := detailHTMLTemplate.Execute(&out, struct {
		Width     int
		Layout    *DetailLayout
		Hero      bool
		HeroStyle string
		Header    bool
		Image     template.URL
		Texts     []detailText
		Variants  []variantPanel
	}{width, layout, item.Slot == "d1", item.TemplateSnapshot.HeroStyle, item.Slot == "d1" && (item.TemplateSnapshot.HeroStyle == "vertical" || item.TemplateSnapshot.HeroStyle == "album"), source, texts, panels})
	return out.String(), err
}

// 使用独立的无头 Chromium，不操作用户浏览器；最多同时排一张，批次内复用，空闲自动关闭。
var detailRenderSlot = make(chan struct{}, 1)

func detailChromePath(configured string) string {
	if configured != "" {
		return configured
	}
	for _, name := range []string{"chromium", "google-chrome", "chromium-browser", "chrome", "msedge"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	for _, path := range []string{`C:\Program Files\Google\Chrome\Application\chrome.exe`, `C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`} {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path
		}
	}
	return ""
}

func (a *Module) composeDetail(ctx context.Context, item Item, base *image.NRGBA) (*LayoutCheck, []TextCheck, error) {
	panels, err := a.variantPanels(item)
	if err != nil {
		return nil, nil, err
	}
	var markup string
	if composedHero(item) {
		markup, err = heroHTML(item, base)
	} else {
		markup, err = detailHTML(item, base, panels...)
	}
	if err != nil {
		return nil, nil, err
	}
	select {
	case detailRenderSlot <- struct{}{}:
		defer func() { <-detailRenderSlot }()
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
	root, err := a.startDetailBrowser()
	if err != nil {
		return nil, nil, err
	}
	defer a.detailBrowser.release()
	tab, closeChild := chromedp.NewContext(root)
	defer closeChild()
	child, cancel := context.WithTimeout(tab, 60*time.Second)
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	width, _ := imageSize(item.TemplateSnapshot.GenSize)
	var metrics struct {
		Width   int              `json:"width"`
		Height  int              `json:"height"`
		OK      bool             `json:"ok"`
		RowsFit bool             `json:"rowsFit"`
		Texts   []heroTextMetric `json:"texts"`
	}
	var mobileMinFont float64
	var shot []byte
	err = chromedp.Run(child, chromedp.EmulateViewport(int64(width), 800), chromedp.Navigate("about:blank"), chromedp.ActionFunc(func(ctx context.Context) error {
		tree, err := page.GetFrameTree().Do(ctx)
		if err != nil {
			return err
		}
		return page.SetDocumentContent(tree.Frame.ID, markup).Do(ctx)
	}), chromedp.Evaluate(`(async () => {
		await document.fonts.ready;
		await Promise.all(Array.from(document.images).map(i => i.decode()));
		const p = document.querySelector('#page'), b = p.getBoundingClientRect();
		const rowsFit = Array.from(p.querySelectorAll('[data-hero-row]')).every(e => e.scrollWidth <= e.clientWidth);
		const texts = Array.from(document.querySelectorAll('[data-key]')).map(e => {
			const r = e.getBoundingClientRect();
			return {key: e.dataset.key, text: e.textContent, font: parseFloat(getComputedStyle(e).fontSize),
				box: [r.x/b.width, r.y/b.height, r.width/b.width, r.height/b.height],
				ok: r.width > 0 && r.height > 0 && r.right <= b.width && r.bottom <= b.height && e.scrollWidth <= Math.ceil(r.width)};
		});
		return {width: Math.ceil(b.width), height: Math.ceil(b.height), rowsFit,
			ok: b.height > 0 && b.height <= 16000 && document.documentElement.scrollWidth <= b.width, texts};
	})()`, &metrics, func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) }), chromedp.ActionFunc(func(ctx context.Context) error {
		if !metrics.RowsFit {
			return problem(400, "首图文字超出排版范围，请缩短创作标题或调整商品资料")
		}
		if !metrics.OK || metrics.Width != width || len(metrics.Texts) != len(item.Texts) || int64(metrics.Width)*int64(metrics.Height) > 40_000_000 {
			return fmt.Errorf("详情排版超出画布或内容过长，请缩短正文")
		}
		for index, text := range metrics.Texts {
			if !text.OK || text.Key != item.Texts[index].Key || text.Text != item.Texts[index].Text {
				return fmt.Errorf("详情文字排版不完整：%s", text.Key)
			}
		}
		if composedHero(item) && item.TemplateSnapshot.HeroDesign.Version >= 2 {
			var err error
			mobileMinFont, err = checkHeroMobile(item, base.Rect, metrics.Texts)
			if err != nil {
				return err
			}
		}
		return nil
	}), chromedp.ActionFunc(func(ctx context.Context) error {
		var err error
		shot, err = page.CaptureScreenshot().WithClip(&page.Viewport{Width: float64(metrics.Width), Height: float64(metrics.Height), Scale: 1}).WithCaptureBeyondViewport(true).Do(ctx)
		return err
	}))
	if err != nil {
		return nil, nil, fmt.Errorf("详情 HTML 排版失败：%w", err)
	}
	file := fmt.Sprintf("AI出图/detail-%d-%x.png", item.ID, sha256.Sum256(shot))
	if err = a.writeDetailFile(item.ListingID, file, shot); err != nil {
		return nil, nil, err
	}
	checks := []TextCheck{}
	for index, text := range metrics.Texts {
		expected := item.Texts[index]
		checks = append(checks, TextCheck{Key: text.Key, Expect: expected.Text, Found: text.Text, Pass: true, Critical: expected.Critical || critical(expected.Text), Box: text.Box})
	}
	layout := item.TemplateSnapshot.DetailLayout
	if marketingHero(item) {
		layout = &DetailLayout{Key: "hero_copy", Name: "首图营销排版"}
	} else if composedHero(item) {
		layout = &DetailLayout{Key: "hero_colors", Name: "首图颜色说明"}
	}
	baseData, err := pngBytes(base)
	if err != nil {
		return nil, nil, err
	}
	return &LayoutCheck{Pass: true, MobileMinFont: mobileMinFont, Key: layout.Key, Name: layout.Name, File: file, SHA256: fmt.Sprintf("%x", sha256.Sum256(shot)), BaseSHA256: fmt.Sprintf("%x", sha256.Sum256(baseData)), SourcesSHA256: variantSnapshotHash(item), Width: metrics.Width, Height: metrics.Height, Texts: append([]ExpectedText{}, item.Texts...)}, checks, nil
}

func (a *Module) writeDetailFile(listingID int64, name string, data []byte) error {
	root := a.ListingDir(listingID)
	if err := os.MkdirAll(filepath.Join(root, "AI出图"), 0700); err != nil {
		return err
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.WriteFile(name, data, 0600)
}

func (a *Module) composedImage(item Item) (*image.NRGBA, error) {
	check := item.Hard.Layout
	if check == nil || !check.Pass || core.JS(check.Texts) != core.JS(item.Texts) {
		return nil, problem(409, "详情排版尚未完成或文字已变化")
	}
	if composedHero(item) && item.TemplateSnapshot.HeroDesign.Version >= 2 && check.MobileMinFont < 12 {
		return nil, problem(409, "首图尚未通过手机文字检查，请重新排版")
	}
	if check.SourcesSHA256 != variantSnapshotHash(item) {
		return nil, problem(409, "规格实拍快照已变化，请重新排版")
	}
	root, err := os.OpenRoot(a.ListingDir(item.ListingID))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	data, err := root.ReadFile(check.File)
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != check.SHA256 {
		return nil, problem(409, "详情排版文件已变化，请重新复核")
	}
	base, err := a.outputImage(item)
	if err != nil {
		return nil, err
	}
	baseData, err := pngBytes(base)
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(baseData)) != check.BaseSHA256 {
		return nil, problem(409, "无字图已变化，请重新排版")
	}
	output, err := decodePNG(data)
	if err != nil {
		return nil, err
	}
	if output.Rect.Size() != image.Pt(check.Width, check.Height) {
		return nil, problem(409, "详情排版尺寸不正确")
	}
	return output, nil
}

func (a *Module) retextDetailLayout(ctx context.Context, old Item, job core.Job) error {
	if old.SetID != nil {
		defer func() { _ = a.refreshSet(context.WithoutCancel(ctx), *old.SetID) }()
	}
	if _, err := a.authorize(ctx, job.UserID, old.ListingID, core.CreativeRun); err != nil {
		return err
	}
	copy := job.Params["hero_copy_texts"] != nil
	base, err := a.heroLayoutBase(old, copy)
	if err != nil {
		return err
	}
	key, text := stringValue(job.Params["key"]), stringValue(job.Params["text"])
	if old.TemplateSnapshot.PackagingReference != nil {
		return problem(409, "包装展示的 AI 示意标识固定")
	}
	item := old
	item.Texts = append([]ExpectedText{}, old.Texts...)
	if copy {
		texts, err := typed[[]ExpectedText](job.Params["hero_copy_texts"])
		if err != nil {
			return err
		}
		item, err = withHeroCopyTexts(old, stringValue(job.Params["hero_layout"]), texts)
		if err != nil {
			return err
		}
		key, text = item.Texts[0].Key, item.Texts[0].Text
	} else if style := stringValue(job.Params["hero_layout"]); style != "" {
		item, err = mobileHeroItem(old, style)
		if err != nil {
			return err
		}
		key, text = item.Texts[0].Key, item.Texts[0].Text
	}
	found := false
	for index := range item.Texts {
		if item.Texts[index].Key == key {
			item.Texts[index].Text = text
			item.Texts[index].Critical = item.Texts[index].Critical || critical(text)
			found = true
		}
	}
	if !found {
		return problem(400, "文字 key 不存在")
	}
	layout, checks, err := a.composeDetail(ctx, item, base)
	if err != nil {
		return err
	}
	item.Hard.Layout, item.Hard.Text = layout, checks
	product, err := a.PipelineProduct(item.ListingID)
	if err != nil {
		return err
	}
	err = a.applyWordChecks(product, &item.Hard, item.Texts)
	if err != nil {
		return err
	}
	if !hardPass(item.Hard) {
		return problem(409, "文字排版未通过检查，已保留原图")
	}
	data, err := pngBytes(base)
	if err != nil {
		return err
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	next, err := a.replaceItemTx(ctx, tx, old, job.UserID, false, "")
	if err != nil {
		return err
	}
	item.ID, item.Attempt, item.AutoAttempt = next.ID, next.Attempt, next.AutoAttempt
	if _, err = tx.ExecContext(ctx, "UPDATE creative_items SET template_snapshot=? WHERE id=?", core.JS(item.TemplateSnapshot), item.ID); err != nil {
		return err
	}
	item.Human, item.Error = "", ""
	item.Route = "manual"
	item.RouteReasons = []string{"文字已重新排版，请核对后通过"}
	item.OutputAssetID, err = assets.SaveOutput(ctx, tx, a.Core, assets.OutputRequest{ProductID: product.ID, ParentID: old.OutputAssetID, PNG: data, Source: "ai_edited", Title: "HTML 改字 " + item.Slot, Op: core.Object{"item_id": item.ID, "operation": "html_retext", "key": key, "text": text, "layout": layout.Key}, UserID: job.UserID})
	if err != nil {
		return err
	}
	if err = saveItemResult(ctx, tx, item); err != nil {
		return err
	}
	detail := core.Object{"mode": "html", "previous_id": old.ID, "key": key, "text": text}
	if copy {
		detail["texts"] = item.Texts
	}
	if err = auditTx(ctx, tx, job.UserID, "creative.retext", "creative_item", item.ID, detail); err != nil {
		return err
	}
	return tx.Commit()
}
