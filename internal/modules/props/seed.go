package props

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
	"xstudio/internal/core"
)

type propSeed struct {
	Prop
	Key string `json:"key"`
}

func (module *Module) AfterMigrate() error {
	dir := filepath.Join(module.Cfg.TemplateDir, "生图道具")
	root, err := os.OpenRoot(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	seeds := []propSeed{}
	keys := map[string]bool{}
	names := map[string]bool{}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		raw, err := root.ReadFile(entry.Name())
		if err != nil {
			return err
		}
		var incoming propSeed
		if err = json.Unmarshal(raw, &incoming); err != nil {
			return fmt.Errorf("道具种子格式不正确：%s", entry.Name())
		}
		incoming.Key = strings.TrimSpace(incoming.Key)
		incoming.Name = strings.TrimSpace(incoming.Name)
		incoming.Kind = strings.TrimSpace(incoming.Kind)
		incoming.Description = strings.TrimSpace(incoming.Description)
		if incoming.Key == "" || keys[incoming.Key] {
			return fmt.Errorf("道具种子的 key 为空或重复：%s", entry.Name())
		}
		if utf8.RuneCountInString(incoming.Name) < 1 || utf8.RuneCountInString(incoming.Name) > 40 || names[incoming.Name] {
			return fmt.Errorf("道具种子的名称不正确或重复：%s", entry.Name())
		}
		if kindName(incoming.Kind) == "" {
			return fmt.Errorf("道具种子的种类不正确：%s", entry.Name())
		}
		if utf8.RuneCountInString(incoming.Description) < 1 || utf8.RuneCountInString(incoming.Description) > 1000 {
			return fmt.Errorf("道具种子的描述长度不正确：%s", entry.Name())
		}
		if err = validSize(incoming.SizeCM); err != nil {
			return fmt.Errorf("道具种子 %s：%w", entry.Name(), err)
		}
		keys[incoming.Key] = true
		names[incoming.Name] = true
		seeds = append(seeds, incoming)
	}
	for _, incoming := range seeds {
		var id int64
		if err = module.DB.QueryRow("SELECT coalesce((SELECT id FROM props WHERE name=? AND shop_id IS NULL ORDER BY id LIMIT 1),0)", incoming.Name).Scan(&id); err != nil {
			return err
		}
		if id != 0 {
			continue
		}
		now := core.Now()
		result, err := module.DB.Exec(`INSERT INTO props(shop_id,name,kind,description,size_cm,created_by,created_at,updated_at) VALUES(NULL,?,?,?,?,0,?,?)`, incoming.Name, incoming.Kind, incoming.Description, core.JS(incoming.SizeCM), now, now)
		if err != nil {
			return err
		}
		id, err = result.LastInsertId()
		if err != nil {
			return err
		}
		module.AuditUser(0, "", "prop.create", "prop", id, core.Object{"name": incoming.Name, "builtin_key": incoming.Key})
	}
	return nil
}
