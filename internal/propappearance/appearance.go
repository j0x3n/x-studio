// Package propappearance loads frozen, confirmed material views for renderers.
package propappearance

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"xstudio/internal/geometry"
)

const (
	MaxImagePixels = 40_000_000
	MaxFileBytes   = 64 << 20
)

// ValidImageSize bounds decoding of frozen images at their original dimensions.
func ValidImageSize(width, height int) bool {
	return width > 0 && height > 0 && width <= MaxImagePixels/height
}

type AppearanceView struct {
	View   string          `json:"view"`
	RefID  int64           `json:"ref_id"`
	URL    string          `json:"url"`
	Width  int             `json:"width"`
	Height int             `json:"height"`
	Camera geometry.Camera `json:"camera"`
	SHA256 string          `json:"sha256"`
	File   string          `json:"file,omitempty"`
}

type AppearanceSnapshot struct {
	ID           int64            `json:"id"`
	ModelVersion int              `json:"model_version"`
	Description  string           `json:"description"`
	Spec         geometry.Spec    `json:"spec"`
	Views        []AppearanceView `json:"views"`
}

type appearanceQuery interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func ResolveAppearance(ctx context.Context, q appearanceQuery, propID, setID int64, modelVersion int) (AppearanceSnapshot, error) {
	snapshot := AppearanceSnapshot{ID: setID, ModelVersion: modelVersion}
	var spec, views string
	err := q.QueryRowContext(ctx, `SELECT description,spec,views FROM prop_appearance_sets
		WHERE id=? AND prop_id=? AND model_version=? AND phase='confirmed'`, setID, propID, modelVersion).
		Scan(&snapshot.Description, &spec, &views)
	if errors.Is(err, sql.ErrNoRows) {
		return snapshot, fmt.Errorf("已确认的道具材质效果图不存在或模型版本不匹配")
	}
	if err != nil {
		return snapshot, err
	}
	if json.Unmarshal([]byte(spec), &snapshot.Spec) != nil || json.Unmarshal([]byte(views), &snapshot.Views) != nil ||
		validateSnapshot(snapshot, propID) != nil {
		return snapshot, fmt.Errorf("已确认的道具材质效果图记录不完整")
	}
	return snapshot, nil
}

func LoadAppearanceTextures(dataDir string, snapshot AppearanceSnapshot) ([]geometry.TextureView, error) {
	if err := validateSnapshot(snapshot, 0); err != nil {
		return nil, err
	}
	textures := make([]geometry.TextureView, 0, len(snapshot.Views))
	for _, view := range snapshot.Views {
		im, err := LoadView(dataDir, view)
		if err != nil {
			return nil, err
		}
		textures = append(textures, geometry.TextureView{Image: im, Camera: view.Camera})
	}
	return textures, nil
}

func LoadView(dataDir string, view AppearanceView) (image.Image, error) {
	if _, err := validateView(view); err != nil {
		return nil, err
	}
	dataRoot, err := os.OpenRoot(dataDir)
	if err != nil {
		return nil, fmt.Errorf("材质效果图目录不可用")
	}
	defer dataRoot.Close()
	root, err := dataRoot.OpenRoot("props")
	if err != nil {
		return nil, fmt.Errorf("材质效果图目录不可用")
	}
	defer root.Close()
	file, err := root.Open(filepath.FromSlash(view.File))
	if err != nil {
		return nil, fmt.Errorf("材质效果图文件不可用")
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, MaxFileBytes+1))
	if err != nil || len(raw) > MaxFileBytes {
		return nil, fmt.Errorf("材质效果图无法读取")
	}
	hash := sha256.Sum256(raw)
	if hex.EncodeToString(hash[:]) != view.SHA256 {
		return nil, fmt.Errorf("材质效果图文件已变化")
	}
	config, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || config.Width != view.Width || config.Height != view.Height {
		return nil, fmt.Errorf("材质效果图尺寸不正确")
	}
	im, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("材质效果图无法解码")
	}
	return im, nil
}

// VerifyView checks the complete frozen image without retaining decoded pixels.
func VerifyView(dataDir string, view AppearanceView) error {
	_, err := LoadView(dataDir, view)
	return err
}

func VerifyAppearanceTextures(dataDir string, snapshot AppearanceSnapshot) error {
	if err := validateSnapshot(snapshot, 0); err != nil {
		return err
	}
	for _, view := range snapshot.Views {
		if err := VerifyView(dataDir, view); err != nil {
			return err
		}
	}
	return nil
}

func validateSnapshot(snapshot AppearanceSnapshot, propID int64) error {
	if snapshot.ID < 1 || snapshot.ModelVersion < 1 || geometry.Validate(snapshot.Spec) != nil || len(snapshot.Views) < 5 || len(snapshot.Views) > 6 {
		return fmt.Errorf("道具材质效果图记录不完整")
	}
	views := map[string]bool{}
	refIDs := map[int64]bool{}
	for _, view := range snapshot.Views {
		viewPropID, err := validateView(view)
		if propID == 0 {
			propID = viewPropID
		}
		if err != nil || propID != viewPropID || views[view.View] || refIDs[view.RefID] {
			return fmt.Errorf("道具材质效果图视角记录不正确")
		}
		views[view.View], refIDs[view.RefID] = true, true
	}
	for _, name := range []string{"main", "left", "right", "top", "back"} {
		if !views[name] {
			return fmt.Errorf("道具材质效果图记录不完整")
		}
	}
	return nil
}

func validateView(view AppearanceView) (int64, error) {
	invalid := fmt.Errorf("材质效果图视角记录不正确")
	switch view.View {
	case "main", "left", "right", "top", "back":
	case "bottom":
		if view.Camera.Yaw != 0 || view.Camera.Pitch != -90 {
			return 0, invalid
		}
	default:
		return 0, invalid
	}
	if view.RefID < 1 || !ValidImageSize(view.Width, view.Height) || len(view.SHA256) != 64 {
		return 0, invalid
	}
	if _, err := hex.DecodeString(view.SHA256); err != nil {
		return 0, invalid
	}
	dir, file, ok := strings.Cut(view.File, "/")
	propID, err := strconv.ParseInt(dir, 10, 64)
	if !ok || err != nil || propID < 1 || strconv.FormatInt(propID, 10) != dir ||
		path.Base(file) != file || path.Ext(file) != ".png" || !filepath.IsLocal(filepath.FromSlash(file)) || strings.ContainsAny(file, "\\:") {
		return 0, invalid
	}
	if geometry.ValidateCamera(view.Camera) != nil {
		return 0, invalid
	}
	return propID, nil
}
