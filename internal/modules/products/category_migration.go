package products

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"xstudio/internal/core"
)

func (a *Module) migrateCategories(tx *sql.Tx) error {
	_, e := tx.Exec(`CREATE TABLE categories(id INTEGER PRIMARY KEY,key TEXT UNIQUE NOT NULL,name TEXT NOT NULL,sort INTEGER NOT NULL DEFAULT 0,disabled INTEGER NOT NULL DEFAULT 0,attrs TEXT NOT NULL DEFAULT '[]',codes TEXT NOT NULL DEFAULT '[]',slots TEXT NOT NULL DEFAULT '{}',rules TEXT NOT NULL DEFAULT '',banned TEXT NOT NULL DEFAULT '[]',default_template TEXT NOT NULL DEFAULT '',created_at TEXT,updated_at TEXT);`)
	if e != nil {
		return e
	}
	slots := a.Slots
	if len(slots) == 0 {
		slots = []byte(`{}`)
	}
	_, e = tx.Exec(`INSERT INTO categories(id,key,name,sort,codes,slots,created_at,updated_at) VALUES(1,'pearl','珍珠',10,?,?,?,?)`, core.JS(pearlCodes()), string(slots), core.Now(), core.Now())
	if e != nil {
		return e
	}
	if e = core.AddColumns(tx, "products", [][2]string{{"category_id", "INTEGER REFERENCES categories(id) DEFAULT 1"}}); e != nil {
		return e
	}
	if _, e = tx.Exec("UPDATE products SET category_id=1"); e != nil {
		return e
	}
	rows, e := tx.Query("SELECT id,info FROM products")
	if e != nil {
		return e
	}
	type productInfo struct {
		id   int64
		info string
	}
	var items []productInfo
	for rows.Next() {
		var v productInfo
		if e = rows.Scan(&v.id, &v.info); e != nil {
			rows.Close()
			return e
		}
		items = append(items, v)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	for _, v := range items {
		var info map[string]json.RawMessage
		if e = json.Unmarshal([]byte(v.info), &info); e != nil {
			return e
		}
		if old, ok := info["category"]; ok {
			if _, exists := info["style"]; !exists {
				info["style"] = old
				delete(info, "category")
				if _, e = tx.Exec("UPDATE products SET info=? WHERE id=?", core.JS(info), v.id); e != nil {
					return e
				}
			}
		}
	}
	return nil
}
func pearlCodes() []core.CategoryCode {
	groups := []struct {
		g     string
		names []string
	}{{"A 白底", []string{"平放正面", "立起或 45°", "每个颜色或规格"}}, {"B 微距", []string{"珍珠表面生长纹", "珍珠光泽和反光", "配件做工", "925 印记", "背面与连接结构", "珍珠微瑕"}}, {"C 尺寸", []string{"钢尺参照", "一元硬币参照", "指尖或手心", "同部位各尺寸佩戴"}}, {"D 佩戴", []string{"佩戴正面", "佩戴侧面 45°", "半身或整体佩戴", "生活感佩戴", "叠戴或成套搭配"}}, {"E 场景", []string{"深蓝丝绒", "米白亚麻布", "大理石纹场景", "打开的包装盒", "手托托盘批量实拍（不校色）"}}, {"F 包装", []string{"礼盒和品牌卡", "打开的礼盒", "打包好的快递"}}}
	descriptions := map[string][2]string{
		"A1": {"商品整件平放正面俯拍，白色或浅色背景，四周留白", "白底图"},
		"A2": {"立起或斜 45° 拍，展示厚度和立体结构", "白底图备选"},
		"A3": {"每个颜色 / 规格各一张，角度一致", "主图第 5 张（多规格并排）"},
		"B1": {"珍珠表面微距，能看到生长纹", "主图第 3 张、详情页真假屏"},
		"B2": {"珍珠的光泽和反光", "主图第 3 张备选、详情页细节"},
		"B3": {"配件做工特写（扣头、银托、隔珠、镶嵌等）", "详情页细节"},
		"B4": {"925 等材质印记特写", "详情页细节"},
		"B5": {"扣头、绳结、戒托、耳针/耳夹或夹齿等连接结构", "详情页细节"},
		"B6": {"珍珠的小瑕疵", "详情页细节"},
		"C1": {"放在钢尺上，看得到刻度", "尺寸"},
		"C2": {"和硬币放一起", "尺寸"},
		"C3": {"放在指尖或手心", "尺寸"},
		"C4": {"同一部位（手腕、颈部、手指或耳部）分别佩戴各个尺寸", "尺寸（最直观）"},
		"D1": {"佩戴部位（手腕、颈部、手指、发间或耳部）正对镜头特写", "首图、佩戴屏"},
		"D2": {"佩戴部位微侧 45° 或自然抬手角度", "佩戴屏"},
		"D3": {"半身或整体入镜，展示佩戴后的比例与搭配", "佩戴屏"},
		"D4": {"日常动作中自然佩戴（如抬手、整理头发、拿杯子、翻书）", "首图第一候选"},
		"D5": {"与其他手链、项链、耳饰或配饰叠戴搭配", "佩戴屏"},
		"E1": {"放在深蓝丝绒上", "首图备选、详情页首屏"},
		"E2": {"放在米白亚麻布上", "场景"},
		"E3": {"大理石面配小物", "场景"},
		"E4": {"放在打开的包装盒里", "规格或礼盒"},
		"E5": {"托盘上很多颗散珠或很多件成品一起拍", "主图第 2 张原相机实拍、详情页真假屏"},
		"F1": {"合上的礼盒加品牌卡", "包装"},
		"F2": {"打开的礼盒，饰品在里面", "包装"},
		"F3": {"打包好的快递", "包装"},
	}
	out := []core.CategoryCode{}
	for _, g := range groups {
		for i, n := range g.names {
			code := fmt.Sprintf("%c%d", g.g[0], i+1)
			suffix := ""
			if code == "A3" {
				suffix = "规格"
			}
			if code == "C4" {
				suffix = "尺寸"
			}
			out = append(out, core.CategoryCode{Code: code, Group: g.g, Name: n, Desc: descriptions[code][0], Use: descriptions[code][1], Suffix: suffix})
		}
	}
	return out
}
