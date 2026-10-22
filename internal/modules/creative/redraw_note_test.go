package creative

import (
	"context"
	"strings"
	"testing"
	"xstudio/internal/core"
)

func TestAutomaticRetriesKeepManualRedrawNote(t *testing.T) {
	f := newFixture(t)
	review := passingReview()
	review.Checks["style"], review.Score = "fail", 45
	f.fake.review = &review
	tpl := testTemplate("none")
	tpl.Kind, tpl.Slot = "main", "main1"
	set, _ := f.makeSet(t, tpl, 1)
	if err := f.run(t, "creative.main", "creative_set", set.ID, 1, core.Object{}); err != nil {
		t.Fatal(err)
	}
	items, err := f.a.currentItems(context.Background(), set.ID)
	if err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
	firstID := items[0].ID
	f.settings(t, core.Object{"max_auto_redraw": 2})
	note := "只拍耳部近景，画面下缘不出现锁骨"
	if err = f.run(t, "creative.item", "creative_item", firstID, 1, core.Object{"note": note}); err != nil {
		t.Fatal(err)
	}
	rows, err := f.a.DB.Query("SELECT prompt FROM creative_items WHERE set_id=? AND id>? ORDER BY id", set.ID, firstID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var prompt string
		if err = rows.Scan(&prompt); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(prompt, note) {
			t.Fatalf("retry %d lost manual framing: %s", count, prompt)
		}
		count++
	}
	if err = rows.Err(); err != nil || count != 3 {
		t.Fatal("expected manual attempt and two automatic retries", count, err)
	}
}
