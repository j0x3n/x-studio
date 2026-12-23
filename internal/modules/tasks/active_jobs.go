package tasks

import (
	"database/sql"
	"log"
	"net/http"
	"time"
	"xstudio/internal/core"
)

// 全局出图进度条用：当前用户自己提交的生图后台任务。
// 排队 / 处理中的都列出，刚结束的（成功或失败）多留几分钟，让前端能弹出「完成了」的提示。
// 商品识别、内容推荐、文案等任务由对应表单就地显示进度。
const activeJobKinds = "'pipeline','creative.main','creative.detail','creative.item','assets.views_generate','assets.views_enhance','assets.model_generate','assets.tryon','assets.workbench','assets.process','props.generate','props.views','scenes.plate'"

const (
	activeJobKeep   = 3 * time.Minute // 结束后还留多久
	activeJobExpire = 6 * time.Hour   // 排队 / 处理中超过这个时间，当作异常残留，不再显示
)

type activeJob struct {
	ID          int64  `json:"id"`
	Kind        string `json:"kind"`
	TargetType  string `json:"target_type"`
	TargetID    int64  `json:"target_id"`
	Status      string `json:"status"`
	Progress    int    `json:"progress"`
	Message     string `json:"message"`
	ProductID   int64  `json:"product_id,omitempty"`
	ProductName string `json:"product_name,omitempty"`
	Done        int    `json:"done,omitempty"`  // 出图套里已出图的张数
	Total       int    `json:"total,omitempty"` // 出图套里要出的总张数
	CreatedAt   string `json:"created_at"`
	FinishedAt  string `json:"finished_at"`
}

func (a *Module) activeJobs(w http.ResponseWriter, r *http.Request) {
	u := core.CurrentUser(r)
	now := time.Now().UTC()
	keep := now.Add(-activeJobKeep).Format(time.RFC3339Nano)
	expire := now.Add(-activeJobExpire).Format(time.RFC3339Nano)
	rows, err := a.DB.Query(`SELECT id,kind,target_type,target_id,status,progress,message,created_at,finished_at FROM jobs
WHERE user_id=? AND kind IN (`+activeJobKinds+`)
AND ((status IN ('queued','running') AND created_at>=?) OR (status IN ('done','failed','canceled') AND finished_at>=?))
ORDER BY id DESC LIMIT 30`, u.ID, expire, keep)
	if err != nil {
		writeErr(w, err, "读取进行中的任务失败：", "读取进行中的任务失败")
		return
	}
	defer rows.Close()
	items := []activeJob{}
	for rows.Next() {
		var j activeJob
		if err = rows.Scan(&j.ID, &j.Kind, &j.TargetType, &j.TargetID, &j.Status, &j.Progress, &j.Message, &j.CreatedAt, &j.FinishedAt); err != nil {
			writeErr(w, err, "读取进行中的任务失败：", "读取进行中的任务失败")
			return
		}
		items = append(items, j)
	}
	if err = rows.Err(); err != nil {
		writeErr(w, err, "读取进行中的任务失败：", "读取进行中的任务失败")
		return
	}
	// 商品名、出图套进度只是补充信息，查不到（表还没建、对象被删）就留空，不影响列表
	for i := range items {
		j := &items[i]
		j.ProductID, j.ProductName = a.jobProduct(j.TargetType, j.TargetID)
		if j.TargetType == "creative_set" && (j.Status == "queued" || j.Status == "running") {
			j.Done, j.Total = a.setProgress(j.TargetID)
			if j.Total > 0 {
				if p := j.Done * 100 / j.Total; p > j.Progress {
					j.Progress = min(p, 99)
				}
			}
		}
	}
	core.WriteJSON(w, 200, core.Object{"items": items})
}

func (a *Module) jobProduct(targetType string, id int64) (int64, string) {
	var query string
	switch targetType {
	case "product":
		query = "SELECT p.id,p.name FROM products p WHERE p.id=?"
	case "listing":
		query = "SELECT p.id,p.name FROM listings l JOIN products p ON p.id=l.product_id WHERE l.id=?"
	case "creative_recommendation":
		query = "SELECT p.id,p.name FROM creative_recommendations r JOIN listings l ON l.id=r.listing_id JOIN products p ON p.id=l.product_id WHERE r.id=?"
	case "creative_set":
		query = "SELECT p.id,p.name FROM creative_sets s JOIN listings l ON l.id=s.listing_id JOIN products p ON p.id=l.product_id WHERE s.id=?"
	case "creative_item":
		query = "SELECT p.id,p.name FROM creative_items i JOIN listings l ON l.id=i.listing_id JOIN products p ON p.id=l.product_id WHERE i.id=?"
	default:
		return 0, ""
	}
	var pid int64
	var name string
	if err := a.DB.QueryRow(query, id).Scan(&pid, &name); err != nil {
		if err != sql.ErrNoRows {
			log.Printf("读取任务所属商品失败：%v", err)
		}
		return 0, ""
	}
	return pid, name
}

func (a *Module) setProgress(setID int64) (done, total int) {
	err := a.DB.QueryRow("SELECT count(*),COALESCE(SUM(CASE WHEN output_asset_id>0 THEN 1 ELSE 0 END),0) FROM creative_items WHERE set_id=? AND superseded=0", setID).Scan(&total, &done)
	if err != nil {
		return 0, 0
	}
	return done, total
}
