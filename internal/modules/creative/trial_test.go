package creative

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"xstudio/internal/core"
)

func TestTrialSelectsOneWearShotAndRejectsInvalidSequence(t *testing.T) {
	f := newFixture(t)
	f.source(t)
	f.configureModel(t)
	tpl := testTemplate("model")
	tpl.Key, tpl.Slot, tpl.Count = "detail_wear", "d4", 2
	tpl.Wear = &Wear{Slot: "female_main", BodyPart: "auto", Framing: "half_body"}
	if err := f.a.storeTemplate(context.Background(), tpl, 1); err != nil {
		t.Fatal(err)
	}
	path := "/api/creative/templates/detail_wear/trial"
	for _, seq := range []int{-1, 0, 3} {
		f.request(t, "POST", path, core.Object{"listing_id": f.listingID, "seq": seq}, 400)
	}
	if f.scalar(t, "SELECT count(*) FROM creative_items") != 0 || f.scalar(t, "SELECT count(*) FROM jobs") != 0 {
		t.Fatal("invalid selection queued work")
	}
	for _, seq := range []int{1, 2} {
		body := core.Object{"listing_id": f.listingID}
		if seq == 2 {
			body["seq"] = seq
		}
		created := f.request(t, "POST", path, body, 202)
		id := int64(number(created["item_id"]))
		item, err := f.a.item(context.Background(), id)
		if err != nil || item.Seq != seq || item.SetID != nil || item.WearType != "earring" || item.TemplateSnapshot.Photography == nil {
			t.Fatal(item, err)
		}
		want := "overall styling"
		if seq == 2 {
			want = "tight ear detail"
		}
		if !strings.Contains(shotPrompt(item), want) {
			t.Fatal("wrong frozen shot", shotPrompt(item))
		}
		got := f.request(t, "GET", fmt.Sprintf("/api/creative/items/%d", id), nil, 200)
		if int(number(got["seq"])) != seq || got["template_key"] != tpl.Key {
			t.Fatal(got)
		}
	}
	if f.scalar(t, "SELECT count(*) FROM creative_items") != 2 || f.scalar(t, "SELECT count(*) FROM jobs") != 2 || f.fake.images.Load() != 0 {
		t.Fatal("each selection must queue exactly one image")
	}
}

func TestQueuedWearTrialsKeepFrozenTypeThroughGeneration(t *testing.T) {
	f := newFixture(t)
	requireDetailChrome(t, f)
	f.source(t)
	f.configureModel(t)
	tpl := testTemplate("model")
	tpl.Key, tpl.Slot, tpl.Count = "detail_wear", "d4", 2
	tpl.Wear = &Wear{Slot: "female_main", BodyPart: "auto", Framing: "half_body"}
	if err := f.a.storeTemplate(context.Background(), tpl, 1); err != nil {
		t.Fatal(err)
	}
	created := []core.Object{}
	for _, seq := range []int{1, 2} {
		created = append(created, f.request(t, "POST", "/api/creative/templates/detail_wear/trial", core.Object{"listing_id": f.listingID, "seq": seq}, 202))
	}
	// 排队后改款式，不能使已冻结的耳饰任务改为项链或丢失穿戴部位。
	f.exec(t, "UPDATE products SET info=? WHERE id=?", core.JS(core.Object{"style": "项链"}), f.productID)
	for _, queued := range created {
		if err := f.runJob(t, int64(number(queued["job_id"]))); err != nil {
			t.Fatal(err)
		}
		item, err := f.a.item(context.Background(), int64(number(queued["item_id"])))
		if err != nil || item.WearType != "earring" || item.OutputAssetID == 0 || item.ModelID == 0 || len(item.ModelRefIDs) == 0 {
			t.Fatal("queued trial lost its frozen wearing type", item, err)
		}
	}
	if f.fake.images.Load() != 2 {
		t.Fatal("wear trials must generate one image each", f.fake.images.Load())
	}
}

func TestTrialNeverAutomaticallyRedrawsFailedReview(t *testing.T) {
	f := newFixture(t)
	f.source(t)
	f.settings(t, core.Object{"max_auto_redraw": 2})
	review := passingReview()
	review.Checks["style"], review.Score = "fail", 45
	f.fake.review = &review
	tpl := testTemplate("redraw")
	tpl.Kind, tpl.Slot = "main", "main1"
	if err := f.a.storeTemplate(context.Background(), tpl, 1); err != nil {
		t.Fatal(err)
	}
	created := f.request(t, "POST", "/api/creative/templates/"+tpl.Key+"/trial", core.Object{"listing_id": f.listingID}, 202)
	if err := f.runJob(t, int64(number(created["job_id"]))); err != nil {
		t.Fatal(err)
	}
	id := int64(number(created["item_id"]))
	got := f.request(t, "GET", fmt.Sprintf("/api/creative/items/%d", id), nil, 200)
	if f.fake.images.Load() != 1 || got["route"] != "manual" || stringValue(got["output_url"]) == "" || f.scalar(t, "SELECT count(*) FROM creative_items") != 1 {
		t.Fatal("trial must retain one result for manual review", f.fake.images.Load(), got)
	}
}
