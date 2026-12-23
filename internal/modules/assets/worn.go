package assets

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"xstudio/internal/core"
	"xstudio/internal/media"
)

type WornRequest struct {
	UserID            int64
	ModelID           int64
	ReferenceID       int64
	ProductID         int64
	SourceAssets      []int64
	BodyPart          string
	Framing           string
	FrozenComposition bool
	Size              string
	Prompt            string
	StyleRefs         []image.Image
}

type WornError struct {
	Status  int
	Message string
}

func WornReferenceID(ctx context.Context, c *core.Core, modelID, shopID int64, bodyPart, framing string) (int64, error) {
	id, _, err := WornReferenceProfile(ctx, c, modelID, shopID, bodyPart, framing)
	return id, err
}

// WornReferenceProfile selects the identity reference and description in the same read.
func WornReferenceProfile(ctx context.Context, c *core.Core, modelID, shopID int64, bodyPart, framing string) (int64, string, error) {
	preferred, secondary := bodyPart, bodyPart
	if bodyPart == "head" {
		secondary = "upper_body"
	}
	if framing == "half_body" && bodyPart != "head" {
		preferred, secondary = "upper_body", "full_body"
	}
	var refID int64
	var description string
	err := c.DB.QueryRowContext(ctx, `SELECT r.id,m.description FROM model_references r JOIN shop_models m ON m.id=r.model_id
		WHERE m.id=? AND (m.shop_id IS NULL OR m.shop_id=?) AND m.archived=0 AND r.deleted_at=''
		ORDER BY (r.body_part=?) DESC,(r.body_part=?) DESC,(r.id=m.cover_reference_id) DESC,r.id LIMIT 1`,
		modelID, shopID, preferred, secondary).Scan(&refID, &description)
	return refID, description, err
}

func (e *WornError) Error() string               { return e.Message }
func wornError(status int, message string) error { return &WornError{status, message} }

// WornIdentityReference loads the exact selected identity for a listing's model edit.
func WornIdentityReference(c *core.Core, u core.User, shopID, modelID, refID int64) (image.Image, string, error) {
	if u.Disabled || u.Role.Scope == "shares" || !u.Has(core.ModelView) || !u.Has(core.AssetProcess) {
		return nil, "", wornError(403, "没有模特或图片处理权限")
	}
	a := New(c)
	m, err := a.getModel(u, modelID, true)
	if err != nil || (m.ShopID != 0 && m.ShopID != shopID) {
		return nil, "", wornError(404, "模特不存在或不属于当前店铺")
	}
	ref, err := a.reference(modelID, refID)
	if err != nil {
		return nil, "", wornError(404, "模特参考图不存在")
	}
	root, err := a.modelRoot(modelID)
	if err != nil {
		return nil, "", wornError(409, "模特参考图不可读取")
	}
	defer root.Close()
	data, err := workbenchRead(root, ref.File)
	if err != nil {
		return nil, "", wornError(409, "模特参考图不可读取")
	}
	if _, _, err = imageConfig(data); err != nil {
		return nil, "", wornError(409, "模特参考图不可读取")
	}
	im, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", wornError(409, "模特参考图不可读取")
	}
	return im, fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

func GenerateWorn(ctx context.Context, c *core.Core, req WornRequest) ([]byte, core.Object, error) {
	a := New(c)
	validate := func() (core.User, ShopModel, error) {
		u, err := c.User(req.UserID)
		if err != nil || u.Disabled || u.Role.Scope == "shares" || !u.Has(core.ModelView) || !u.Has(core.AssetProcess) {
			return u, ShopModel{}, wornError(403, "没有模特或图片处理权限")
		}
		if !c.CanProduct(u, req.ProductID) {
			return u, ShopModel{}, wornError(404, "商品不存在")
		}
		m, err := a.getModel(u, req.ModelID, true)
		if err != nil {
			return u, m, wornError(404, "模特不存在或已归档")
		}
		var count int
		err = c.DB.QueryRowContext(ctx, "SELECT count(*) FROM listings WHERE product_id=? AND shop_id=?", req.ProductID, m.ShopID).Scan(&count)
		if err != nil || (m.ShopID != 0 && count == 0) {
			return u, m, wornError(404, "商品不属于模特店铺")
		}
		return u, m, nil
	}
	_, m, err := validate()
	if err != nil {
		return nil, nil, err
	}
	if !validBodyPart(req.BodyPart) || (req.Framing != "closeup" && req.Framing != "half_body") || (req.Size != "1024x1024" && req.Size != "1024x1536" && req.Size != "1536x1024") || len(req.SourceAssets) < 1 || len(req.SourceAssets) > 2 {
		return nil, nil, wornError(400, "商品参考、身体部位或画幅不正确")
	}
	refs := []image.Image{}
	seen := map[int64]bool{}
	for _, id := range req.SourceAssets {
		ph, e := a.asset(id)
		if e != nil || ph.ProductID != req.ProductID || ph.Archived || seen[id] {
			return nil, nil, wornError(404, "商品参考图不存在")
		}
		if ph.Media == "video" {
			return nil, nil, wornError(400, "视频不能用来试穿试戴")
		}
		if media.AIMade(ph.Photo) {
			return nil, nil, wornError(400, "商品参考必须是实拍或抠图")
		}
		seen[id] = true
		if ph.HasVerifiedEnhancement() {
			ph.File = ph.EnhancedFile
		}
		im, e := a.sourceImage(workbenchSource{input: workbenchInput{AssetID: &id}, asset: ph}, req.UserID)
		if e != nil {
			return nil, nil, e
		}
		refs = append(refs, im)
	}
	var rid int64
	// 半身取人物身份照，局部取对应部位；不能让耳部裁切决定所有景别。
	if req.ReferenceID > 0 {
		err = c.DB.QueryRowContext(ctx, `SELECT id FROM model_references WHERE id=? AND model_id=? AND deleted_at=''`,
			req.ReferenceID, m.ID).Scan(&rid)
	} else {
		rid, err = WornReferenceID(ctx, c, m.ID, m.ShopID, req.BodyPart, req.Framing)
	}
	if err != nil {
		return nil, nil, wornError(400, "模特还没有固定参考图")
	}
	ref, err := a.referenceImage(m.ID, rid)
	if err != nil {
		return nil, nil, err
	}
	refs = append(refs, ref)
	for _, style := range req.StyleRefs {
		if len(refs) >= 3 {
			break
		}
		if style == nil {
			return nil, nil, wornError(400, "风格参考图不正确")
		}
		refs = append(refs, style)
	}
	if _, _, err = validate(); err != nil {
		return nil, nil, err
	}
	actor := core.Actor(ctx)
	actor.UserID = req.UserID
	ctx = core.WithAIActor(ctx, actor)
	data, err := c.EditImageSize(ctx, req.GenerationPrompt(), refs, req.Size)
	if err != nil {
		return nil, nil, err
	}
	if _, _, err = validate(); err != nil {
		return nil, nil, err
	}
	for _, id := range req.SourceAssets {
		ph, e := a.asset(id)
		if e != nil || ph.ProductID != req.ProductID || ph.Archived || ph.Media == "video" || media.AIMade(ph.Photo) {
			return nil, nil, wornError(404, "商品参考图已变化或不存在")
		}
	}
	if _, err = a.reference(m.ID, rid); err != nil {
		return nil, nil, wornError(404, "模特参考图不存在")
	}
	op := core.Object{"source_asset_ids": req.SourceAssets, "model_id": m.ID, "model_ref_ids": []int64{rid}, "model": c.Model(core.Actor(ctx).Feature, c.Cfg.ImageModel), "size": req.Size, "body_part": req.BodyPart, "framing": req.Framing}
	if req.FrozenComposition {
		op["framing_source"] = "brand_plan"
	}
	return data, op, nil
}

const wornIdentity = "The model reference establishes identity and skin tone, not a mandatory crop or pose. Keep ordinary adult anatomy, a relaxed chin and natural neck and shoulders; never copy exaggerated neck length or slimming from a reference. Preserve the product's actual metal color and material. "

func (req WornRequest) GenerationPrompt() string {
	guidance := WornFramingPrompt(req.BodyPart, req.Framing)
	if req.FrozenComposition {
		guidance = wornIdentity + "Use the confirmed composition for the shot and crop. Preserve the item's actual wearing position, visible construction, attachment, proportions and natural contact at the " + req.BodyPart + ". Keep visible anatomy and joints natural and connected. Preserve actual drape and support without inventing hidden hardware, changing the product's size or adding accessories."
	}
	if strings.Contains(req.Prompt, guidance) {
		return req.Prompt
	}
	return req.Prompt + "\n" + guidance
}

// WornFramingPrompt 同时用于试戴、整套出图和复核，景别优先于参考图的裁切。
func WornFramingPrompt(bodyPart, framing string) string {
	common := wornIdentity
	if framing == "full_body" {
		return common + "Shot framing: a full-length person with the complete head, face, hands and feet inside the frame. Show the product at its actual wearing position; do not enlarge it to compensate for a wider shot."
	}
	if bodyPart == "head" {
		if framing == "half_body" {
			return common + "Shot framing: a hairstyle overview with the complete crown, hair silhouette and relaxed shoulders visible. Use a rear three-quarter or side view when the hair accessory is worn at the back; show the full face and eyes only when its actual front placement permits. Keep the supplied hairstyle and correct attachment position instead of moving the clip to the ear or inventing a different fastening."
		}
		return common + "Shot framing: a closer side or rear three-quarter view of the hair accessory and its attachment to real hair strands. Show enough of the head and hairstyle to explain where it is fixed. Preserve the visible teeth, hinge, barrette or pin construction from the product reference; do not invent hidden mechanisms. No floating clip, scalp penetration, ear piercing or stretched neck."
	}
	if framing == "half_body" {
		prompt := common + "Shot framing: a natural upper-body portrait with the complete face, both eyes, chin and shoulders inside the frame. Keep the worn product visible at the " + bodyPart + "; adjust the pose without stretching the neck. Do not crop off the eyes or repeat a body-part close-up."
		switch bodyPart {
		case "neck":
			prompt += " Include the complete visible necklace or pendant and its drape against the neckline. Widen the torso framing for a long chain instead of shortening it or elongating the neck. Do not infer chain length or a fixed pendant drop when measurements are unknown."
		case "wrist", "hand":
			prompt += " Bring the relaxed hand and wrist naturally into the torso frame with the forearm connected through a believable elbow and shoulder. Show how the accessory relates to the sleeve. Do not shrink the hand, twist the wrist or add unrelated rings or bracelets."
		}
		return prompt
	}
	switch bodyPart {
	case "ear":
		return common + "Shot framing: tight ear detail with one complete nearby eye, adjacent cheek and jaw in a natural, balanced composition. Keep the earlobe and earring clear and more prominent than in the overview portrait. Allow a natural amount of neck, shoulder line, collarbone or clothing neckline when they balance the picture; do not crop tightly merely to exclude them. Preserve ordinary anatomy and do not lengthen or slim the neck to fill the canvas."
	case "neck":
		return common + "Shot framing: a necklace detail with the lower face, natural shoulders and complete visible chain or pendant. Keep its route around the neck and relationship to the neckline clear. Widen the shot when the chain does not fit; do not clip off the pendant, shorten the chain or stretch the neck. Hidden clasp structure and exact drop length must not be invented."
	case "wrist":
		return common + "Shot framing: a bracelet detail containing the wrist, relaxed hand and enough forearm to show a continuous natural connection. Use a different arm angle from the overview without twisting the wrist. Preserve the visible loop, clasp and bead arrangement; do not add beads, cut through skin or invent an unseen clasp. No unrelated stacked jewelry."
	case "hand":
		return common + "Shot framing: a ring detail on a relaxed hand with a complete wearing finger and neighboring fingers for anatomical context. Keep natural joints and the visible band construction. Do not add fingers, fuse the ring with skin, change its setting or guess an exact finger width."
	}
	return common + "Shot framing: a close-up of the " + bodyPart + " and worn product, with enough adjacent anatomy to make placement clear. A full face is optional for this detail; do not stretch the body to fill the canvas."
}

type OutputRequest struct {
	ProductID int64
	ParentID  int64
	PNG       []byte
	Source    string
	Title     string
	Tags      []string
	Op        core.Object
	UserID    int64
}

func SaveOutput(ctx context.Context, tx *sql.Tx, c *core.Core, req OutputRequest) (int64, error) {
	u, err := core.ScanUser(tx.QueryRowContext(ctx, core.UserQuery+" WHERE u.id=?", req.UserID))
	if err != nil || u.Disabled || u.Role.Scope == "shares" || !u.Has(core.CreativeRun) {
		return 0, wornError(http.StatusForbidden, "没有 AI 出图权限")
	}
	var allowed int
	err = tx.QueryRowContext(ctx, `SELECT count(*) FROM products p WHERE p.id=? AND (? OR p.created_by=? OR EXISTS(SELECT 1 FROM listings l JOIN user_shops us ON us.shop_id=l.shop_id WHERE l.product_id=p.id AND us.user_id=?))`, req.ProductID, u.Role.Key == "admin", u.ID, u.ID).Scan(&allowed)
	if err != nil {
		return 0, err
	}
	if allowed == 0 {
		return 0, wornError(404, "商品不存在")
	}
	if err = validateWornOutputTx(ctx, tx, u, req); err != nil {
		return 0, err
	}
	if req.Source != "ai_generated" && req.Source != "ai_edited" {
		return 0, wornError(400, "成品来源不正确")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(req.PNG))
	if err != nil || int64(cfg.Width)*int64(cfg.Height) > 40_000_000 {
		return 0, wornError(400, "成品不是有效 PNG")
	}
	if _, err = png.Decode(bytes.NewReader(req.PNG)); err != nil {
		return 0, wornError(400, "成品 PNG 已损坏")
	}
	var parent any
	if req.ParentID != 0 {
		var pid int64
		if err = tx.QueryRowContext(ctx, "SELECT product_id FROM assets WHERE id=?", req.ParentID).Scan(&pid); err != nil || pid != req.ProductID {
			return 0, wornError(404, "主要参考图不存在")
		}
		parent = req.ParentID
	}
	found := false
	for _, tag := range req.Tags {
		if tag == "AI出图" {
			found = true
		}
	}
	if !found {
		req.Tags = append(req.Tags, "AI出图")
	}
	name := fmt.Sprintf("原图/AI出图/%x.png", randomOutputID())
	if err = os.MkdirAll(filepath.Join(c.Dir(req.ProductID), "原图", "AI出图"), 0700); err != nil {
		return 0, err
	}
	root, err := os.OpenRoot(c.Dir(req.ProductID))
	if err != nil {
		return 0, err
	}
	defer root.Close()
	if err = root.WriteFile(name, req.PNG, 0600); err != nil {
		return 0, err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO assets(product_id,parent_id,file,orig_name,width,height,source,kind,tags,op,created_by,created_at,updated_at,title,ai_generated) VALUES(?,?,?,?,?,?,?,'output',?,?,?,?,?,?,1)`, req.ProductID, parent, name, req.Title, cfg.Width, cfg.Height, req.Source, core.JS(req.Tags), core.JS(req.Op), req.UserID, core.Now(), core.Now(), req.Title)
	if err != nil {
		_ = root.Remove(name)
		return 0, err
	}
	id, err := result.LastInsertId()
	if err == nil {
		request, _ := http.NewRequestWithContext(ctx, "POST", "http://localhost/", nil)
		err = core.AuditTx(tx, request, "assets.creative_output", "asset", id, req.Op)
		if err == nil {
			_, err = tx.ExecContext(ctx, "UPDATE audit_log SET user_id=? WHERE id=last_insert_rowid()", req.UserID)
		}
	}
	return id, err
}

func randomOutputID() []byte {
	token := make([]byte, 16)
	if _, err := rand.Read(token); err != nil {
		panic(err)
	}
	return token
}

func validateWornOutputTx(ctx context.Context, tx *sql.Tx, u core.User, req OutputRequest) error {
	op := req.Op
	if nested, ok := op["worn"].(map[string]any); ok {
		op = nested
	}
	var worn struct {
		ModelID      int64   `json:"model_id"`
		ReferenceIDs []int64 `json:"model_ref_ids"`
		SourceIDs    []int64 `json:"source_asset_ids"`
	}
	if err := json.Unmarshal([]byte(core.JS(op)), &worn); err != nil {
		return wornError(400, "模特来源记录不正确")
	}
	if worn.ModelID == 0 {
		return nil
	}
	if !u.Has(core.ModelView) || !u.Has(core.AssetProcess) {
		return wornError(403, "没有模特或图片处理权限")
	}
	var count int
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM shop_models m LEFT JOIN shops s ON s.id=m.shop_id WHERE m.id=? AND m.archived=0 AND (m.shop_id IS NULL OR (s.archived=0 AND EXISTS(SELECT 1 FROM listings l WHERE l.shop_id=m.shop_id AND l.product_id=?) AND (? OR EXISTS(SELECT 1 FROM user_shops us WHERE us.shop_id=m.shop_id AND us.user_id=?))))`, worn.ModelID, req.ProductID, u.Role.Key == "admin", u.ID).Scan(&count)
	if err != nil {
		return err
	}
	if count == 0 {
		return wornError(404, "模特不存在或已归档")
	}
	for _, id := range worn.ReferenceIDs {
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM model_references WHERE model_id=? AND id=? AND deleted_at=''", worn.ModelID, id).Scan(&count); err != nil {
			return err
		}
		if count == 0 {
			return wornError(404, "模特参考图不存在")
		}
	}
	for _, id := range worn.SourceIDs {
		ph, err := core.ScanPhoto(tx.QueryRowContext(ctx, "SELECT "+core.PhotoColumns+" FROM assets WHERE id=? AND product_id=? AND archived=0", id, req.ProductID))
		if err != nil || media.AIMade(ph) {
			return wornError(404, "商品参考图已变化或不存在")
		}
		if ph.Media == "video" {
			return wornError(400, "视频不能用来试穿试戴")
		}
	}
	return nil
}
