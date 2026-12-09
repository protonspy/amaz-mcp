package exdb

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSearchPortuguese(t *testing.T) {
	db, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if db.Count() < 800 {
		t.Fatalf("only %d exercises", db.Count())
	}
	cases := map[string]string{
		"supino reto":       "Barbell Bench Press - Medium Grip",
		"cadeira extensora": "Leg Extensions",
		"leg press":         "Leg Press",
		"elevação lateral":  "Side Lateral Raise",
		"elevação pélvica":  "Barbell Hip Thrust",
		"prancha":           "Plank",
		"rosca martelo":     "Hammer Curls",
		"tríceps corda":     "Triceps Pushdown - Rope Attachment",
	}
	for q, want := range cases {
		hits, tr := db.Search(q, Filters{}, 8)
		found := false
		for _, h := range hits {
			if h.Name == want {
				found = true
			}
		}
		if !found {
			names := []string{}
			for _, h := range hits {
				names = append(names, h.Name)
			}
			t.Errorf("%q (%q): %q not in %v", q, tr, want, names)
		}
	}
	hits, _ := db.Search("", Filters{Muscle: "peito", Equipment: "halter"}, 50)
	if len(hits) == 0 {
		t.Fatal("no chest dumbbell exercises")
	}
	for _, h := range hits {
		if h.Equipment != "dumbbell" {
			t.Fatalf("filter leak: %+v", h)
		}
	}
}

func TestAnimationOffline(t *testing.T) {
	src := os.Getenv("EXDB_SAMPLE_DIR") // two JPEGs 0.jpg / 1.jpg
	if src == "" {
		t.Skip("set EXDB_SAMPLE_DIR")
	}
	dir := t.TempDir()
	frames := []string{filepath.Join(src, "a0.jpg"), filepath.Join(src, "a1.jpg")}
	if err := animation(frames, filepath.Join(dir, "x.gif")); err != nil {
		t.Fatal(err)
	}
	if err := sideBySide(frames[0], frames[1], filepath.Join(dir, "x.jpg")); err != nil {
		t.Fatal(err)
	}
	if out := os.Getenv("EXDB_OUT"); out != "" {
		b, _ := os.ReadFile(filepath.Join(dir, "x.gif"))
		os.WriteFile(out, b, 0o644)
	}
}
