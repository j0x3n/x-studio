package products

import (
	"database/sql"
	"strings"
	"xstudio/internal/core"
)

func migrateViewsAndPlans(tx *sql.Tx) error {
	_, err := tx.Exec(`ALTER TABLE categories ADD COLUMN views TEXT NOT NULL DEFAULT '[]';
ALTER TABLE products ADD COLUMN based_on_id INTEGER REFERENCES products(id) ON DELETE SET NULL;
ALTER TABLE products ADD COLUMN plan_id INTEGER;
ALTER TABLE products ADD COLUMN plan_overrides TEXT NOT NULL DEFAULT '{}';
CREATE INDEX products_plan ON products(plan_id);`)
	return err
}

func migrateStyleNeutralCategories(tx *sql.Tx) error {
	var codes, views, slots, rules string
	if tx.QueryRow("SELECT codes,views,slots,rules FROM categories WHERE key='pearl'").Scan(&codes, &views, &slots, &rules) == nil {
		if strings.Contains(codes, "一对平放正面") {
			codes = core.JS(pearlCodes())
		}
		views = strings.ReplaceAll(views, "耳针、耳夹、扣头、绳结", "扣头、绳结、背面或固定结构")
		slots = strings.NewReplacer(
			"优先上耳实拍；没有上耳就用场景图", "优先生活感佩戴；没有佩戴就用场景图",
			"同款多对一起拍", "同款多件一起拍",
			"同一只耳朵戴各个尺寸", "同一部位分别佩戴各个尺寸",
			"同一只耳朵分别戴各个尺寸", "同一部位分别佩戴各个尺寸",
			`"名": "上耳"`, `"名": "佩戴"`,
			`"名":"上耳"`, `"名":"佩戴"`,
		).Replace(slots)
		rules = strings.NewReplacer(
			"配件成色有资料确认是 925 时才写「925 银针」。", "配件成色有资料确认是 925 时才写「925 银扣 / 925 银托 / 925 银针」（按实际款式配件写，不把扣头写成耳针）。",
			"上耳图只看耳饰是否清楚，脸不重要；裁剪时保留耳朵到下颌。", "佩戴图只看饰品是否清楚；裁剪时手链保留手腕，项链保留锁骨到下颌，耳饰保留耳朵到下颌，戒指保留手部，发饰保留发间佩戴区域。",
		).Replace(rules)
		if _, err := tx.Exec("UPDATE categories SET codes=?,views=?,slots=?,rules=? WHERE key='pearl'", codes, views, slots, rules); err != nil {
			return err
		}
	}
	if tx.QueryRow("SELECT codes,views,slots,rules FROM categories WHERE key='crystal'").Scan(&codes, &views, &slots, &rules) == nil {
		views = strings.ReplaceAll(views, "耳针、耳夹、扣头、绳结", "扣头、绳结、背面或固定结构")
		codes = strings.NewReplacer(
			"绳结或扣头", "背面与连接结构",
			"弹力绳结、调节扣、龙虾扣等结构", "弹力绳结、调节扣、龙虾扣、戒托、耳针/耳夹等连接结构",
			"同一手腕戴各尺寸", "同部位各尺寸佩戴",
			"同一只手腕 / 同一个人分别戴各个尺寸，如 C4_8mm", "同一部位（手腕、颈部、手指或耳部）分别佩戴各个尺寸，如 C4_8mm",
			"手腕正面", "佩戴正面",
			"戴在手腕上，正面平拍", "佩戴部位（手腕、颈部、手指、发间或耳部）正对镜头特写",
			"手腕侧面", "佩戴侧面 45°",
			"手腕侧面或抬手的角度", "佩戴部位微侧 45° 或自然抬手角度",
			"颈部或耳部", "半身或整体佩戴",
			"项链、吊坠戴在脖子上，耳饰戴在耳朵上", "半身或整体入镜，展示佩戴后的比例与搭配",
		).Replace(codes)
		slots = strings.ReplaceAll(slots, "同一手腕分别戴各个尺寸", "同一部位分别佩戴各个尺寸")
		if _, err := tx.Exec("UPDATE categories SET codes=?,views=?,slots=?,rules=? WHERE key='crystal'", codes, views, slots, rules); err != nil {
			return err
		}
	}
	return nil
}
