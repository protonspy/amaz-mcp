package fit

import (
	"math"
	"path/filepath"
	"testing"
	"time"
)

func f(v float64) *float64 { return &v }
func i(v int) *int         { return &v }

func open(t *testing.T) *Store {
	t.Helper()
	loc, _ := time.LoadLocation("America/Sao_Paulo")
	s, err := Open(filepath.Join(t.TempDir(), "fit.db"), loc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestSettingsMerge(t *testing.T) {
	s := open(t)
	if _, err := s.UpdateSettings(Settings{Sex: "male", HeightCm: f(178), Targets: &Targets{Kcal: f(2400), ProteinG: f(160)}}); err != nil {
		t.Fatal(err)
	}
	got, err := s.UpdateSettings(Settings{Targets: &Targets{ProteinG: f(170)}, Goal: "cut"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Sex != "male" || *got.HeightCm != 178 || *got.Targets.Kcal != 2400 || *got.Targets.ProteinG != 170 || got.Goal != "cut" {
		t.Fatalf("merge lost data: %+v %+v", got, got.Targets)
	}
	if _, err := s.UpdateSettings(Settings{Sex: "x"}); err == nil {
		t.Fatal("bad sex accepted")
	}
}

func TestMealsWithLibrary(t *testing.T) {
	s := open(t)
	if _, err := s.SaveFood(Food{Name: "Arroz branco cozido", Basis: "100g", Kcal: 128, ProteinG: f(2.5), CarbsG: f(28.1), FatG: f(0.2)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveFood(Food{Name: "Whey", Basis: "portion", Portion: "1 scoop", GramsPerPortion: f(30), Kcal: 120, ProteinG: f(24)}); err != nil {
		t.Fatal(err)
	}
	_, total, err := s.LogMeal("2026-12-01", "12:30", "almoco", "", []MealItem{
		{Food: "arroz branco cozido", Grams: f(150)},
		{Name: "frango grelhado", Kcal: f(250), ProteinG: f(46), FatG: f(6)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if total.Kcal != 442 || total.ProteinG != 49.8 {
		t.Fatalf("total %+v", total)
	}
	if _, total, err = s.LogMeal("2026-12-01", "16:00", "lanche", "", []MealItem{{Food: "whey", Portions: f(2)}}); err != nil || total.ProteinG != 48 {
		t.Fatalf("whey: %+v %v", total, err)
	}
	if _, _, err := s.LogMeal("2026-12-01", "", "", "", []MealItem{{Food: "arroz integral", Grams: f(100)}}); err == nil {
		t.Fatal("unknown food accepted")
	}
	if _, _, err := s.LogMeal("2026-12-01", "", "", "", []MealItem{{Name: "pão"}}); err == nil {
		t.Fatal("item without kcal accepted")
	}
	in, _ := s.DailyIntake("2026-12-01", "2026-12-01")
	if in["2026-12-01"].Kcal != 682 {
		t.Fatalf("day intake %+v", in)
	}
	meals, _ := s.Meals("2026-12-01")
	if len(meals) != 2 || len(meals[0].Items) != 2 {
		t.Fatalf("meals %+v", meals)
	}
	if ok, _ := s.Delete("meal", meals[1].ID); !ok {
		t.Fatal("delete failed")
	}
	in, _ = s.DailyIntake("2026-12-01", "2026-12-01")
	if in["2026-12-01"].Kcal != 442 {
		t.Fatalf("after delete %+v", in)
	}
}

func TestSupplements(t *testing.T) {
	s := open(t)
	day := s.Today()
	s.SetSupplement(Supplement{Name: "Creatina", Dose: f(5), Unit: "g", Timing: "manhã"})
	s.SetSupplement(Supplement{Name: "Vitamina D", Dose: f(2000), Unit: "UI", Timing: "manhã"})
	s.SetSupplement(Supplement{Name: "Cafeína", Dose: f(200), Unit: "mg", Timing: "pré-treino", Frequency: "training_days"})
	logged, err := s.LogDoses(day, "08:00", "manhã", nil)
	if err != nil || len(logged) != 2 || *logged[0].Dose == 0 {
		t.Fatalf("timing log: %+v %v", logged, err)
	}
	v, _, err := s.View(day, false)
	if err != nil {
		t.Fatal(err)
	}
	status := map[string]string{}
	for _, x := range v.Supplements {
		status[x["name"].(string)] = x["status"].(string)
	}
	if status["Creatina"] != "taken" || status["Cafeína"] != "not_due" {
		t.Fatalf("status %v", status)
	}
	v, _, _ = s.View(day, true)
	for _, x := range v.Supplements {
		if x["name"] == "Cafeína" && x["status"] != "pending" {
			t.Fatalf("training day caffeine %v", x)
		}
	}
	p, _ := s.SetSupplement(Supplement{Name: "creatina", Dose: f(3)})
	if *p.Dose != 3 || p.Unit != "g" || p.Timing != "manhã" {
		t.Fatalf("update lost fields %+v", p)
	}
}

func TestStrengthAndReport(t *testing.T) {
	s := open(t)
	s.UpdateSettings(Settings{Sex: "male", BirthDate: "1990-05", HeightCm: f(180), Targets: &Targets{Kcal: f(2500), ProteinG: f(160)}})
	log := func(date string, w float64, reps int) {
		_, err := s.LogSession(Session{Date: date, Name: "A", Exercises: []Exercise{
			{Exercise: "Supino reto barra", Muscle: "peito", Sets: []Set{{Reps: i(10), WeightKg: f(40), Kind: "warmup"}, {Reps: i(reps), WeightKg: f(w)}, {Reps: i(reps), WeightKg: f(w)}}},
			{Exercise: "Barra fixa", Muscle: "costas", Sets: []Set{{Reps: i(8)}, {Reps: i(7)}}},
		}})
		if err != nil {
			t.Fatal(err)
		}
	}
	log("2026-11-02", 60, 8)
	log("2026-11-05", 62.5, 8)
	log("2026-11-09", 65, 8)
	sum := Summarise([]Set{{Reps: i(10), WeightKg: f(40), Kind: "warmup"}, {Reps: i(8), WeightKg: f(65)}})
	if sum.WorkingSets != 1 || sum.BestE1RM != 82.3 || sum.TopSet != "65 kg x 8" {
		t.Fatalf("summary %+v", sum)
	}
	if b := s.BestE1RMBefore("supino reto barra", "2026-11-09"); b != 79.2 {
		t.Fatalf("best before %v", b)
	}
	hist, _ := s.ExerciseSessions("SUPINO RETO BARRA", "", 2)
	if len(hist) != 2 || hist[0].Date != "2026-11-09" {
		t.Fatalf("history %+v", hist)
	}
	// weight falls 0.5 kg/week while eating 2300 kcal -> TDEE ~ 2300 + 550
	start, _ := time.Parse(DateLayout, "2026-11-01")
	for d := 0; d < 28; d++ {
		day := start.AddDate(0, 0, d).Format(DateLayout)
		s.LogMeal(day, "12:00", "", "", []MealItem{{Name: "dia", Kcal: f(2300), ProteinG: f(150)}})
		if d%2 == 0 {
			s.LogBody(Body{Date: day, Time: "07:00", WeightKg: f(85 - 0.5*float64(d)/7)})
		}
	}
	r, err := s.Report("2026-11-01", "2026-11-28")
	if err != nil {
		t.Fatal(err)
	}
	body := r["body"].(map[string]any)
	if body["weight_trend_kg_per_week"].(float64) != -0.5 {
		t.Fatalf("trend %v", body)
	}
	tdee := r["adaptive_tdee"].(map[string]any)
	if math.Abs(tdee["kcal"].(float64)-2850) > 5 || tdee["confidence"] != "good" {
		t.Fatalf("tdee %v", tdee)
	}
	str := r["strength"].(map[string]any)
	if str["working_sets_by_muscle"].(map[string]int)["peito"] != 6 {
		t.Fatalf("sets %v", str)
	}
	if prs := str["personal_records"].([]map[string]any); len(prs) != 2 {
		t.Fatalf("prs %v", prs)
	}
	if n, err := s.RenameExercise("barra fixa", "Barra fixa pronada", ""); err != nil || n != 6 {
		t.Fatalf("rename %d %v", n, err)
	}
	ex, _ := s.Exercises()
	if len(ex) != 2 {
		t.Fatalf("catalog after rename %+v", ex)
	}
	v, _, _ := s.View("2026-11-27", false)
	if v.BMR == nil || v.BMR["kcal"].(float64) < 1600 {
		t.Fatalf("bmr %v", v.BMR)
	}
}

func TestBMR(t *testing.T) {
	if b, _ := BMR("male", 80, 180, 30); b != 1780 {
		t.Fatalf("male %v", b)
	}
	if b, _ := BMR("female", 60, 165, 30); b != 1320 {
		t.Fatalf("female %v", b)
	}
	if a, ok := AgeOn("1990-12-10", "2026-12-09"); !ok || a != 35 {
		t.Fatalf("age %v", a)
	}
}
