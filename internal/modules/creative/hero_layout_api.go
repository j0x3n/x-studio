package creative

import (
	"fmt"
	"image"
	"net/http"
	"slices"
	"strings"

	"xstudio/internal/core"
)

type heroLayoutRequest struct {
	Layout   string    `json:"layout"`
	HeroCopy *HeroCopy `json:"hero_copy"`
	Revision string    `json:"revision"`
}

func mobileHeroItem(old Item, style string) (Item, error) {
	if !composedHero(old) || old.OutputAssetID == 0 {
		return Item{}, problem(409, "这张图没有可重新排版的首图底图")
	}
	if !validHeroLayout(style) {
		return Item{}, problem(400, "首图排版不正确")
	}
	item := old
	design := *old.TemplateSnapshot.HeroDesign
	design.Version, design.Layout = max(design.Version, 2), style
	item.TemplateSnapshot.HeroDesign = &design
	item.Texts = nil
	for _, text := range old.Texts {
		if text.Key == "hero_colors" {
			item.Texts = []ExpectedText{text}
			break
		}
	}
	if err := validateMobileHeroText(item); err != nil {
		return Item{}, err
	}
	return item, nil
}

func withHeroCopyTexts(old Item, style string, texts []ExpectedText) (Item, error) {
	if nativeBrandHero(old) {
		return Item{}, problem(409, "品牌整图的品牌文字随整图生成，请在成品审核中核对")
	}
	if !isStoneHero(old) || old.TemplateSnapshot.HeroDesign == nil || old.OutputAssetID == 0 {
		return Item{}, problem(409, "这张图没有可重新排版的首图底图")
	}
	if style != "editorial" {
		return Item{}, problem(400, "首图营销排版不正确")
	}
	if err := validateHeroCopyTexts(texts); err != nil {
		return Item{}, err
	}
	item := old
	design := *old.TemplateSnapshot.HeroDesign
	design.Version, design.Layout = heroCopyVersion, style
	item.TemplateSnapshot.HeroDesign = &design
	item.Texts = slices.Clone(texts)
	return item, nil
}

func (a *Module) heroCopyLayoutItem(old Item, style string, copy *HeroCopy) (Item, error) {
	if old.TemplateSnapshot.HeroDesign == nil {
		return Item{}, problem(409, "这张图没有可重新排版的首图底图")
	}
	if copy != nil {
		headline := strings.TrimSpace(copy.Headline)
		if err := validateHeroHeadline(headline); err != nil {
			return Item{}, err
		}
	}
	product, err := a.PipelineProduct(old.ListingID)
	if err != nil {
		return Item{}, err
	}
	var texts []ExpectedText
	if marketingHero(old) {
		texts = slices.Clone(old.Texts)
		if copy != nil && len(texts) > 0 {
			texts[0].Text = strings.TrimSpace(copy.Headline)
		}
	} else if copy != nil {
		texts = heroCopyTexts(copy.Headline, productHeroCopyFacts(product, old.TemplateSnapshot.HeroDesign.Colors))
	}
	item, err := withHeroCopyTexts(old, style, texts)
	if err != nil {
		return Item{}, err
	}
	if err = a.validateHeroCopyWords(product, item.Texts); err != nil {
		return Item{}, err
	}
	return item, nil
}

func (a *Module) heroLayoutBase(old Item, copy bool) (*image.NRGBA, error) {
	if !copy || old.Hard.Layout != nil || len(old.Texts) != 0 {
		if _, err := a.composedImage(old); err != nil {
			return nil, err
		}
	}
	return a.outputImage(old)
}

func (a *Module) heroLayoutPreviews(w http.ResponseWriter, r *http.Request) {
	old, ok := a.itemScope(w, r)
	if !ok {
		return
	}
	if old.Superseded || a.itemBusy(old) {
		core.Fail(w, 409, "图片已有新版本或正在处理中，请刷新后重试")
		return
	}
	var in heroLayoutRequest
	if r.ContentLength != 0 && !core.Decode(w, r, &in) {
		return
	}
	copy := in.HeroCopy != nil || marketingHero(old)
	base, err := a.heroLayoutBase(old, copy)
	if err != nil {
		fail(w, err)
		return
	}
	items := []core.Object{}
	styles := []string{"editorial", "centered", "band"}
	response := core.Object{}
	if copy {
		styles = []string{"editorial"}
	}
	for _, style := range styles {
		var item Item
		name := heroLayoutNames[style]
		if copy {
			item, err = a.heroCopyLayoutItem(old, style, in.HeroCopy)
			name = "营销排版"
		} else {
			item, err = mobileHeroItem(old, style)
		}
		if err != nil {
			fail(w, err)
			return
		}
		layout, _, err := a.composeDetail(r.Context(), item, base)
		if err != nil {
			fail(w, err)
			return
		}
		items = append(items, core.Object{"key": style, "name": name, "output_url": fmt.Sprintf("/files/listings/%d/%s", item.ListingID, layout.File), "width": layout.Width, "height": layout.Height, "mobile_min_font": layout.MobileMinFont})
		if copy {
			response["texts"], response["revision"] = item.Texts, heroCopyRevision(item)
		}
	}
	if _, err := a.authorize(r.Context(), core.CurrentUser(r).ID, old.ListingID, core.CreativeRun); err != nil {
		fail(w, err)
		return
	}
	a.Audit(r, "creative.hero_layout_preview", "creative_item", old.ID, core.Object{"layouts": styles, "marketing": copy})
	response["items"] = items
	core.WriteJSON(w, 200, response)
}

func (a *Module) heroLayoutApply(w http.ResponseWriter, r *http.Request) {
	old, ok := a.itemScope(w, r)
	if !ok {
		return
	}
	var in heroLayoutRequest
	if !core.Decode(w, r, &in) {
		return
	}
	if in.HeroCopy != nil || marketingHero(old) {
		item, err := a.heroCopyLayoutItem(old, in.Layout, in.HeroCopy)
		if err != nil {
			fail(w, err)
			return
		}
		if in.Revision == "" || in.Revision != heroCopyRevision(item) {
			core.Fail(w, 409, "首图文案或资料已变化，请重新预览")
			return
		}
		a.enqueueItem(w, r, old, core.Object{"operation": "retext", "hero_layout": in.Layout, "hero_copy_texts": item.Texts})
		return
	}
	if _, err := mobileHeroItem(old, in.Layout); err != nil {
		fail(w, err)
		return
	}
	a.enqueueItem(w, r, old, core.Object{"operation": "retext", "hero_layout": in.Layout})
}
