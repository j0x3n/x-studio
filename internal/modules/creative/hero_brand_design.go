package creative

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"strings"

	"xstudio/internal/modules/scenes"
)

const (
	heroBrandVersion      = 5
	heroBrandMonogramOnly = "monogram_only"
)

var nativeBrandShots = map[string]string{
	"navy_showcase":   "A deep navy jewelry showcase, with subtle architectural depth from matte surfaces and warm lateral studio light. Use neutral highlights and gentle falloff to preserve the product's real color. Keep any ledge or background structure understated.",
	"ivory_editorial": "A light editorial photograph with warm ivory paper, fine natural fibers, a gently angled paper edge and soft window-light shadows. Let the product rest naturally on the paper with breathing room around it. Keep the surroundings simple and free of staged display structures.",
	"gilded_geometry": "A contemporary product photograph using restrained matte navy curves and soft-gold paper planes behind the subject. Directional diagonal light and controlled shadows make the curves and planes feel physical. Keep the product immediately readable in front of the surfaces.",
}

func isNativeBrandConcept(key string) bool { return nativeBrandShots[key] != "" }

func nativeBrandHero(item Item) bool {
	d := item.TemplateSnapshot.HeroDesign
	return d != nil && d.Version == heroBrandVersion && d.Brand != nil
}

func nativeBrandShot(design HeroDesign, wear string) string {
	return nativeBrandShotOnSurface(design, wear, nativeBrandShots[design.Concept])
}

func nativeBrandShotOnSurface(design HeroDesign, wear, surface string) string {
	unit := "one complete product unit in the selected color"
	details := "Keep the photographed construction, proportions, color, contours and natural surface details. Preserve any visible hardware exactly as shown. Do not idealize the surfaces, add hardware not shown in the original photographs, or alter the piece count."
	if wear == "earring" {
		unit = "exactly one matching pair of separate earrings"
		details += " Photograph the earrings as small jewelry objects with natural breathing room in the frame; avoid a tight macro crop that exaggerates the fronts. Place the earrings on the same or nearly the same depth plane, with a natural gap and small individual variations. When the originals match, keep their apparent front diameters within about 10% of each other. Retain naturally flattened or irregular contours and show the fine posts completely when they are visible in the originals. Avoid dramatic perspective that enlarges one earring, and use only the settings, attachments or fastenings seen in the product photographs."
	}
	target := strings.TrimSpace(design.PrimaryColor)
	if target == "" {
		target = "the target color visible in the first photograph"
	}
	brief := strings.TrimSpace(design.Brief)
	if brief != "" {
		brief = " Confirmed product notes (show only the selected color even when the notes describe alternatives): " + brief + "."
	}
	return "Create one finished, photorealistic mobile shopping image led by the product. " + surface +
		" Show " + unit + " in " + target + ". The first product photograph is the primary evidence for shape, material, scale and color. Any additional product photograph is only supporting evidence; do not add the alternate colors. " + details +
		brief +
		" Compose for the centered square mobile crop. On a portrait canvas, extend the photography background above and below the square. Keep the complete product and the small original logo inside both the center square and 3:4 crops. The product is the clear focal point. Place the authentic logo as a quiet, small corner signature comfortably inset from the crop edges. Use genuine photographic textures and natural reflections. Render the logo directly in the finished image and keep the image free of any other lettering."
}

func nativeBrandPrompt(item Item, note string) string {
	design := item.TemplateSnapshot.HeroDesign
	brand := design.Brand
	var prompt string
	if design.StyleReference != nil {
		prompt = "Reference 1 is the only source for the target product's exact materials, silhouette, surface, hardware, colors and piece count. Reference 2 supplies the authentic graphic monogram only, as a small corner signature without its square backdrop. Reference 3 guides only the camera angle, surface, light, shadows and spacing of the photograph. Exclude the products and their hardware, logos, retailer text, promotional graphics and numbers shown in reference 3. The finished image may show only the monogram from reference 2 and must contain no other letters, words, numbers, specifications or promotions.\n" + shotPrompt(item)
	} else if design.BrandUsage == heroBrandMonogramOnly {
		prompt = fmt.Sprintf("Input references 1–%d are the original product photographs. Reference %d provides the authentic logo monogram and its palette. Reproduce only the graphic monogram from that reference as a small signature. Do not reproduce its square backdrop as a sticker. No Chinese characters, English words, names, captions, specs, offers, watermarks or other text. The product must dominate the composition.\n%s",
			len(design.References), len(design.References)+1, shotPrompt(item))
	} else {
		prompt = fmt.Sprintf("Input references 1–%d are real product photographs. Reference %d is the original store mark, used only for brand identity, typography and palette. The brand name is exactly %q. Preserve its original monogram and only the original lettering visible in that reference. Do not copy the source logo image's square border or make a floating logo sticker; compose the brand and product as one finished design. Use no other words, offer, caption, sales claim, or watermark.\n%s",
			len(design.References), len(design.References)+1, brand.Name, shotPrompt(item))
	}
	if note = strings.TrimSpace(note); note != "" {
		prompt += "\nAdditional photography requirements (the reference product and permitted brand content still apply): " + note
	}
	return prompt
}

func (a *Module) heroStyleImage(ctx context.Context, shopID, refID int64) (image.Image, string, error) {
	data, err := scenes.New(a.Core).ReadStillReference(ctx, shopID, refID)
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, fs.ErrNotExist) {
		return nil, "", problem(409, "所选静物风格参考图不可用，请重新选择本店参考图")
	}
	if err != nil {
		return nil, "", err
	}
	im, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", problem(409, "静物风格参考图无法读取，请重新上传")
	}
	return im, heroBrandSHA(data), nil
}
