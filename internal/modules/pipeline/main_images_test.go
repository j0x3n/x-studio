package pipeline

import (
	"image"
	"os"
	"path/filepath"
	"testing"
)

func TestCleanMain(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.jpg", "b.jpg", "c.jpg"} {
		if err := saveJPEG(filepath.Join(dir, name), image.NewNRGBA(image.Rect(0, 0, 8, 8)), 92); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name string
		imgs []Object
		want [][]string
	}{
		{"photo missing f", []Object{{"n": 1, "layout": "photo"}}, nil},
		{"photo null f", []Object{{"n": 1, "layout": "photo", "f": nil}}, nil},
		{"photo missing file", []Object{{"n": 1, "layout": "photo", "f": "missing.jpg"}}, nil},
		{"ruler missing f", []Object{{"n": 1, "layout": "ruler"}}, nil},
		{"ruler missing file", []Object{{"n": 1, "layout": "ruler", "f": "missing.jpg"}}, nil},
		{"sizes one survives", []Object{{"n": 1, "layout": "sizes", "items": []Object{{"f": "a.jpg"}, {"f": "missing.jpg"}}}}, nil},
		{"variants one survives", []Object{{"n": 1, "layout": "variants", "items": []Object{{"f": "a.jpg"}, {"f": "missing.jpg"}}}}, nil},
		{"variants empty", []Object{{"n": 1, "layout": "variants", "items": []Object{{"f": "missing.jpg"}}}}, nil},
		{"variants absent items", []Object{{"n": 1, "layout": "variants"}}, nil},
		{"all removed", []Object{{"n": 1, "layout": "photo"}, {"n": 2, "layout": "ruler", "f": "missing.jpg"}, {"n": 3, "layout": "sizes", "items": []Object{{"f": "a.jpg"}}}}, nil},
		{"renumber in input order", []Object{{"n": 8, "layout": "photo", "f": "a.jpg"}, {"n": 2, "layout": "photo", "f": "missing.jpg"}, {"n": 5, "layout": "ruler", "f": "b.jpg"}, {"n": 9, "f": "c.jpg"}}, [][]string{{"a.jpg"}, {"b.jpg"}, {"c.jpg"}}},
		{"sizes remove only missing items", []Object{{"n": 4, "layout": "sizes", "items": []Object{{"f": "a.jpg", "t": "小"}, {"f": "missing.jpg"}, {"f": "b.jpg", "t": "大"}, {"need": "缺 f"}}}}, [][]string{{"a.jpg", "b.jpg"}}},
		{"variants remove unsafe items", []Object{{"n": 5, "layout": "variants", "items": []Object{{"f": "a.jpg"}, {"f": "../a.jpg"}, {"f": "b.jpg"}, {"f": `..\b.jpg`}, {"f": "c.jpg"}}}}, [][]string{{"a.jpg", "b.jpg", "c.jpg"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			main := object(js(Object{"name": "保留款名", "imgs": tc.imgs}))
			before := js(main)
			got := cleanMain(main, dir)
			imgs := got["imgs"].([]any)
			if len(imgs) != len(tc.want) || got["name"] != "保留款名" {
				t.Fatalf("got %s", js(got))
			}
			for i, v := range imgs {
				m := v.(Object)
				if m["n"] != float64(i+1) {
					t.Fatal("noncontinuous n", m)
				}
				files := []string{}
				if items, ok := m["items"].([]any); ok {
					for _, item := range items {
						files = append(files, item.(Object)["f"].(string))
					}
				} else {
					files = append(files, m["f"].(string))
				}
				if js(files) != js(tc.want[i]) {
					t.Fatal(files, tc.want[i])
				}
			}
			if js(main) != before {
				t.Fatal("cleanMain mutated input")
			}
		})
	}
}

func TestPatchProductCleansMain(t *testing.T) {
	f := newFixture(t, nil)
	f.login(t, "admin")
	id := f.product(t)
	dir := filepath.Join(f.a.Dir(id), "照片")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.jpg", "b.jpg"} {
		if err := saveJPEG(filepath.Join(dir, name), image.NewNRGBA(image.Rect(0, 0, 8, 8)), 92); err != nil {
			t.Fatal(err)
		}
	}
	main := Object{"imgs": []Object{{"n": 1, "layout": "photo", "f": "missing.jpg"}, {"n": 4, "layout": "ruler", "f": "a.jpg"}, {"n": 5, "layout": "variants", "items": []Object{{"f": "a.jpg"}, {"f": "missing.jpg"}}}, {"n": 6, "layout": "sizes", "items": []Object{{"f": "a.jpg"}, {"f": "b.jpg"}, {"f": "missing.jpg"}}}}}
	f.req(t, "PATCH", "/api/listings/"+intString(id), Object{"main": main}, 200)
	p, err := f.a.product(id)
	if err != nil {
		t.Fatal(err)
	}
	imgs := p.Main["imgs"].([]any)
	if len(imgs) != 2 || imgs[0].(Object)["n"] != 1.0 || imgs[1].(Object)["n"] != 2.0 || len(imgs[1].(Object)["items"].([]any)) != 2 {
		t.Fatal(js(p.Main))
	}
	f.req(t, "PATCH", "/api/listings/"+intString(id), Object{"main": Object{"imgs": []Object{{"n": 1, "layout": "photo"}}}}, 200)
	p, _ = f.a.product(id)
	if len(p.Main["imgs"].([]any)) != 0 {
		t.Fatal("empty main not saved")
	}
}
