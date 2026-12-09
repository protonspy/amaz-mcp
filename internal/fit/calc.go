package fit

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

func r1(v float64) float64 { return math.Round(v*10) / 10 }

// E1RM is the Epley one-rep-max estimate; only meaningful for 1-12 reps.
func E1RM(weight float64, reps int) (float64, bool) {
	if weight <= 0 || reps <= 0 || reps > 12 {
		return 0, false
	}
	if reps == 1 {
		return weight, true
	}
	return r1(weight * (1 + float64(reps)/30)), true
}

// AgeOn returns the age in whole years on date from YYYY-MM-DD or YYYY-MM.
func AgeOn(birth, date string) (int, bool) {
	var b time.Time
	var err error
	if len(birth) >= 10 {
		b, err = time.Parse(DateLayout, birth[:10])
	} else {
		b, err = time.Parse("2006-01", birth)
	}
	d, err2 := time.Parse(DateLayout, date)
	if err != nil || err2 != nil {
		return 0, false
	}
	age := d.Year() - b.Year()
	if d.YearDay() < b.YearDay() {
		age--
	}
	return age, age > 0 && age < 120
}

// BMR is Mifflin-St Jeor resting energy, kcal/day.
func BMR(sex string, weightKg, heightCm float64, age int) (float64, bool) {
	if weightKg <= 0 || heightCm <= 0 || age <= 0 {
		return 0, false
	}
	base := 10*weightKg + 6.25*heightCm - 5*float64(age)
	switch sex {
	case "male":
		return math.Round(base + 5), true
	case "female":
		return math.Round(base - 161), true
	}
	return 0, false
}

// SetSummary describes one exercise's work in a session.
type SetSummary struct {
	WorkingSets int     `json:"working_sets"`
	TotalReps   int     `json:"total_reps"`
	VolumeKg    float64 `json:"volume_kg"`
	TopSet      string  `json:"top_set,omitempty"`
	BestE1RM    float64 `json:"best_e1rm_kg,omitempty"`
	MaxReps     int     `json:"max_reps,omitempty"`
}

// Summarise computes working sets, volume, top set and best e1RM (warm-ups excluded).
func Summarise(sets []Set) SetSummary {
	var s SetSummary
	var topW float64
	topR := 0
	for _, st := range sets {
		if st.Kind == "warmup" {
			continue
		}
		s.WorkingSets++
		reps := 0
		if st.Reps != nil {
			reps = *st.Reps
		}
		w := val(st.WeightKg)
		s.TotalReps += reps
		s.VolumeKg += w * float64(reps)
		s.MaxReps = max(s.MaxReps, reps)
		if e, ok := E1RM(w, reps); ok && e > s.BestE1RM {
			s.BestE1RM = e
		}
		if w > topW || (w == topW && reps > topR) {
			topW, topR = w, reps
		}
	}
	s.VolumeKg = r1(s.VolumeKg)
	if topR > 0 {
		if topW > 0 {
			s.TopSet = strings.TrimSuffix(strings.TrimSuffix(trimFloat(topW), ".0"), ".") + " kg x " + itoa(topR)
		} else {
			s.TopSet = "peso corporal x " + itoa(topR)
		}
	}
	return s
}

func trimFloat(f float64) string {
	s := strings.TrimRight(strings.TrimRight(ftoa(f), "0"), ".")
	if s == "" {
		return "0"
	}
	return s
}

// ---------------------------------------------------------------- day view

// DayView is the local half of fit_day (watch data is merged by the tool).
type DayView struct {
	Date        string           `json:"date"`
	Meals       []Meal           `json:"meals"`
	Intake      Macros           `json:"intake"`
	Targets     *Targets         `json:"targets,omitempty"`
	Remaining   map[string]any   `json:"remaining,omitempty"`
	Supplements []map[string]any `json:"supplements,omitempty"`
	OtherDoses  []Dose           `json:"other_supplement_doses,omitempty"`
	Strength    []map[string]any `json:"strength_sessions,omitempty"`
	Body        []Body           `json:"body,omitempty"`
	Checkins    map[string]any   `json:"checkin,omitempty"`
	BMR         map[string]any   `json:"bmr,omitempty"`
}

func (s *Store) View(date string, trainingDay bool) (*DayView, Settings, error) {
	set, err := s.Settings()
	if err != nil {
		return nil, set, err
	}
	v := &DayView{Date: date, Targets: set.Targets}
	if v.Meals, err = s.Meals(date); err != nil {
		return nil, set, err
	}
	for _, m := range v.Meals {
		v.Intake.add(m.Total)
	}
	v.Intake = v.Intake.Rounded()
	water := 0.0
	cks, err := s.Checkins(date, date)
	if err != nil {
		return nil, set, err
	}
	if len(cks) > 0 {
		c := map[string]any{}
		for _, ck := range cks {
			water += val(ck.WaterMl)
			for k, p := range map[string]*float64{"energy": ck.Energy, "soreness": ck.Soreness, "stress": ck.Stress, "hunger": ck.Hunger, "sleep_quality": ck.SleepQuality} {
				if p != nil {
					c[k] = *p
				}
			}
			if ck.Pain != "" {
				c["pain"] = ck.Pain
			}
			if ck.Note != "" {
				c["notes"] = append(asStrings(c["notes"]), ck.Note)
			}
		}
		if water > 0 {
			c["water_ml"] = water
		}
		c["entry_ids"] = len(cks)
		v.Checkins = c
	}
	if t := set.Targets; t != nil {
		rem := map[string]any{}
		for k, p := range map[string][2]float64{"kcal": {val(t.Kcal), v.Intake.Kcal}, "protein_g": {val(t.ProteinG), v.Intake.ProteinG},
			"carbs_g": {val(t.CarbsG), v.Intake.CarbsG}, "fat_g": {val(t.FatG), v.Intake.FatG}, "fiber_g": {val(t.FiberG), v.Intake.FiberG}, "water_ml": {val(t.WaterMl), water}} {
			if p[0] > 0 {
				rem[k] = r1(p[0] - p[1])
			}
		}
		v.Remaining = rem
	}
	sessions, err := s.Sessions(date, date)
	if err != nil {
		return nil, set, err
	}
	for _, ss := range sessions {
		exs := []map[string]any{}
		for _, ex := range ss.Exercises {
			exs = append(exs, map[string]any{"exercise": ex.Exercise, "muscle": ex.Muscle, "summary": Summarise(ex.Sets), "sets": ex.Sets})
		}
		m := map[string]any{"id": ss.ID, "name": ss.Name, "exercises": exs}
		if ss.RPE != nil {
			m["rpe"] = *ss.RPE
		}
		if ss.TrackID != "" {
			m["track_id"] = ss.TrackID
		}
		v.Strength = append(v.Strength, m)
	}
	trainingDay = trainingDay || len(sessions) > 0
	doses, err := s.Doses(date, date)
	if err != nil {
		return nil, set, err
	}
	stack, err := s.Supplements(true)
	if err != nil {
		return nil, set, err
	}
	taken := map[string][]Dose{}
	for _, d := range doses[date] {
		taken[strings.ToLower(d.Name)] = append(taken[strings.ToLower(d.Name)], d)
	}
	for _, p := range stack {
		key := strings.ToLower(p.Name)
		st := map[string]any{"name": p.Name, "timing": p.Timing, "frequency": p.Frequency}
		if p.Dose != nil {
			st["dose"] = trimFloat(*p.Dose) + " " + p.Unit
		}
		switch ds := taken[key]; {
		case len(ds) > 0:
			st["status"] = "taken"
			st["times"] = doseTimes(ds)
		case p.Frequency == "as_needed":
			st["status"] = "as_needed"
		case p.Frequency == "training_days" && !trainingDay:
			st["status"] = "not_due"
		default:
			st["status"] = "pending"
		}
		delete(taken, key)
		v.Supplements = append(v.Supplements, st)
	}
	for _, ds := range taken {
		v.OtherDoses = append(v.OtherDoses, ds...)
	}
	if v.Body, err = s.BodyEntries(date, date); err != nil {
		return nil, set, err
	}
	if w, wd, ok := s.LatestWeight(date); ok && set.HeightCm != nil {
		if age, ok := AgeOn(set.BirthDate, date); ok {
			if b, ok := BMR(set.Sex, w, *set.HeightCm, age); ok {
				v.BMR = map[string]any{"kcal": b, "weight_kg": w, "weight_date": wd, "formula": "Mifflin-St Jeor"}
			}
		}
	}
	return v, set, nil
}

func doseTimes(ds []Dose) []string {
	var out []string
	for _, d := range ds {
		t := d.Time
		if t == "" {
			t = "?"
		}
		out = append(out, t)
	}
	return out
}

func asStrings(v any) []string {
	s, _ := v.([]string)
	return s
}

// ------------------------------------------------------------------ report

// Report aggregates a period of the diary.
func (s *Store) Report(from, to string) (map[string]any, error) {
	set, err := s.Settings()
	if err != nil {
		return nil, err
	}
	fromT, _ := time.Parse(DateLayout, from)
	toT, _ := time.Parse(DateLayout, to)
	days := int(toT.Sub(fromT).Hours()/24) + 1
	weeks := float64(days) / 7
	out := map[string]any{"from_date": from, "to_date": to, "days": days}

	// nutrition
	intake, err := s.DailyIntake(from, to)
	if err != nil {
		return nil, err
	}
	nut := map[string]any{"days_logged": len(intake)}
	if len(intake) > 0 {
		var sum Macros
		var kcals []float64
		for _, m := range intake {
			sum.add(m)
			kcals = append(kcals, m.Kcal)
		}
		n := float64(len(intake))
		nut["avg_per_logged_day"] = Macros{sum.Kcal / n, sum.ProteinG / n, sum.CarbsG / n, sum.FatG / n, sum.FiberG / n}.Rounded()
		sort.Float64s(kcals)
		nut["kcal_min_max"] = []float64{kcals[0], kcals[len(kcals)-1]}
		if t := set.Targets; t != nil {
			nut["targets"] = t
			if t.Kcal != nil && *t.Kcal > 0 {
				within := 0
				for _, m := range intake {
					if math.Abs(m.Kcal-*t.Kcal) <= 0.1**t.Kcal {
						within++
					}
				}
				nut["days_kcal_within_10pct"] = within
			}
			if t.ProteinG != nil && *t.ProteinG > 0 {
				hit := 0
				for _, m := range intake {
					if m.ProteinG >= 0.9**t.ProteinG {
						hit++
					}
				}
				nut["days_protein_ge_90pct"] = hit
			}
		}
		if len(intake) < days {
			nut["note"] = "Averages use logged days only; unlogged days are unknown, not zero."
		}
	}
	out["nutrition"] = nut

	// supplements
	stack, err := s.Supplements(true)
	if err != nil {
		return nil, err
	}
	doses, err := s.Doses(from, to)
	if err != nil {
		return nil, err
	}
	sessions, err := s.Sessions(from, to)
	if err != nil {
		return nil, err
	}
	trainingDates := map[string]bool{}
	for _, ss := range sessions {
		trainingDates[ss.Date] = true
	}
	var sup []map[string]any
	for _, p := range stack {
		if p.Frequency == "as_needed" {
			continue
		}
		due, took := 0, 0
		for d := fromT; !d.After(toT); d = d.AddDate(0, 0, 1) {
			ds := d.Format(DateLayout)
			if ds < p.Since || (p.Frequency == "training_days" && !trainingDates[ds]) {
				continue
			}
			due++
			for _, x := range doses[ds] {
				if strings.EqualFold(x.Name, p.Name) {
					took++
					break
				}
			}
		}
		if due > 0 {
			sup = append(sup, map[string]any{"name": p.Name, "days_due": due, "days_taken": took, "adherence_pct": math.Round(100 * float64(took) / float64(due))})
		}
	}
	out["supplements"] = sup

	// strength
	str := map[string]any{"sessions": len(sessions)}
	if len(sessions) > 0 {
		setsByMuscle := map[string]int{}
		var prs []map[string]any
		bestBefore := map[string]float64{}
		seen := map[string]bool{}
		for _, ss := range sessions {
			for _, ex := range ss.Exercises {
				sum := Summarise(ex.Sets)
				m := ex.Muscle
				if m == "" {
					m = "sem_grupo"
				}
				setsByMuscle[m] += sum.WorkingSets
				key := strings.ToLower(ex.Exercise)
				if !seen[key] {
					seen[key] = true
					bestBefore[key] = s.BestE1RMBefore(ex.Exercise, from)
				}
				if sum.BestE1RM > 0 && sum.BestE1RM > bestBefore[key] {
					if bestBefore[key] > 0 {
						prs = append(prs, map[string]any{"date": ss.Date, "exercise": ex.Exercise, "e1rm_kg": sum.BestE1RM, "previous_best_kg": bestBefore[key], "top_set": sum.TopSet})
					}
					bestBefore[key] = sum.BestE1RM
				}
			}
		}
		perWeek := map[string]float64{}
		for m, n := range setsByMuscle {
			perWeek[m] = r1(float64(n) / weeks)
		}
		str["working_sets_by_muscle"] = setsByMuscle
		str["working_sets_per_week_by_muscle"] = perWeek
		str["personal_records"] = prs
		str["sessions_per_week"] = r1(float64(len(sessions)) / weeks)
	}
	out["strength"] = str

	// body
	body, err := s.BodyEntries(from, to)
	if err != nil {
		return nil, err
	}
	bo := map[string]any{"entries": len(body)}
	var xs, ys []float64
	for _, b := range body {
		if b.WeightKg != nil {
			d, _ := time.Parse(DateLayout, b.Date)
			xs = append(xs, d.Sub(fromT).Hours()/24)
			ys = append(ys, *b.WeightKg)
		}
	}
	if len(ys) > 0 {
		bo["weight_first_kg"], bo["weight_last_kg"] = ys[0], ys[len(ys)-1]
		bo["weight_avg_kg"] = r1(mean(ys))
	}
	slope, okSlope := regression(xs, ys)
	if okSlope {
		bo["weight_trend_kg_per_week"] = math.Round(slope*7*100) / 100
		if set.GoalRateKgWeek != nil {
			bo["goal_rate_kg_per_week"] = *set.GoalRateKgWeek
		}
	}
	for _, f := range []struct {
		name string
		get  func(Body) *float64
	}{{"body_fat_pct", func(b Body) *float64 { return b.BodyFatPct }}, {"waist_cm", func(b Body) *float64 { return b.WaistCm }},
		{"hip_cm", func(b Body) *float64 { return b.HipCm }}, {"arm_cm", func(b Body) *float64 { return b.ArmCm }},
		{"chest_cm", func(b Body) *float64 { return b.ChestCm }}, {"thigh_cm", func(b Body) *float64 { return b.ThighCm }}} {
		var first, last *float64
		for _, b := range body {
			if p := f.get(b); p != nil {
				if first == nil {
					first = p
				}
				last = p
			}
		}
		if first != nil && last != first {
			bo[f.name] = map[string]float64{"first": *first, "last": *last, "change": r1(*last - *first)}
		}
	}
	out["body"] = bo

	// adaptive TDEE: intake minus the energy stored/lost (7700 kcal per kg)
	if okSlope && len(intake) > 0 {
		span := xs[len(xs)-1] - xs[0]
		coverage := float64(len(intake)) / float64(days)
		var sum float64
		for _, m := range intake {
			sum += m.Kcal
		}
		avg := sum / float64(len(intake))
		tdee := math.Round(avg - slope*7700)
		est := map[string]any{"kcal": tdee, "avg_intake_kcal": math.Round(avg), "weight_entries": len(ys), "logging_coverage_pct": math.Round(coverage * 100)}
		switch {
		case days >= 21 && span >= 14 && coverage >= 0.8 && len(ys) >= 8:
			est["confidence"] = "good"
		case days >= 14 && span >= 10 && coverage >= 0.6 && len(ys) >= 4:
			est["confidence"] = "rough"
		default:
			est["confidence"] = "insufficient"
			est["note"] = "Needs >= 14 days, meals logged on >= 60% of days and >= 4 weigh-ins spread over >= 10 days."
		}
		out["adaptive_tdee"] = est
	}

	// check-ins
	cks, err := s.Checkins(from, to)
	if err != nil {
		return nil, err
	}
	if len(cks) > 0 {
		agg := map[string][]float64{}
		water := map[string]float64{}
		var pains []string
		for _, c := range cks {
			for k, p := range map[string]*float64{"energy": c.Energy, "soreness": c.Soreness, "stress": c.Stress, "hunger": c.Hunger, "sleep_quality": c.SleepQuality} {
				if p != nil {
					agg[k] = append(agg[k], *p)
				}
			}
			if c.WaterMl != nil {
				water[c.Date] += *c.WaterMl
			}
			if c.Pain != "" {
				pains = append(pains, c.Date+": "+c.Pain)
			}
		}
		ck := map[string]any{"entries": len(cks)}
		for k, v := range agg {
			ck["avg_"+k] = r1(mean(v))
		}
		if len(water) > 0 {
			var w []float64
			for _, v := range water {
				w = append(w, v)
			}
			ck["avg_water_ml_logged_days"] = math.Round(mean(w))
		}
		if len(pains) > 0 {
			ck["pain_reports"] = pains
		}
		out["checkins"] = ck
	}
	return out, nil
}

func (s *Store) BestE1RMBefore(exercise, before string) float64 {
	rows, err := s.db.Query(`SELECT x.reps, x.weight_kg FROM strength_sets x JOIN strength_sessions s ON s.id=x.session_id
		WHERE x.exercise=? COLLATE NOCASE AND s.date < ? AND COALESCE(x.kind,'working') <> 'warmup'`, exercise, before)
	if err != nil {
		return 0
	}
	defer rows.Close()
	best := 0.0
	for rows.Next() {
		var reps *int
		var w *float64
		if rows.Scan(&reps, &w) == nil && reps != nil {
			if e, ok := E1RM(val(w), *reps); ok && e > best {
				best = e
			}
		}
	}
	return best
}

func mean(v []float64) float64 {
	s := 0.0
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}

// regression returns the least-squares slope of y over x (units per day).
func regression(xs, ys []float64) (float64, bool) {
	if len(xs) < 2 || xs[len(xs)-1]-xs[0] < 3 {
		return 0, false
	}
	mx, my := mean(xs), mean(ys)
	var num, den float64
	for i := range xs {
		num += (xs[i] - mx) * (ys[i] - my)
		den += (xs[i] - mx) * (xs[i] - mx)
	}
	if den == 0 {
		return 0, false
	}
	return num / den, true
}

func itoa(i int) string     { return strconv.Itoa(i) }
func ftoa(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) }
