package tools

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/protonspy/amaz-mcp/internal/exdb"
	"github.com/protonspy/amaz-mcp/internal/fit"
	"github.com/protonspy/amaz-mcp/internal/zepp"
)

type fitHandler struct {
	s  *fit.Store
	c  *zepp.Client // may be nil
	ex *exdb.DB     // may be nil
}

// ---------------------------------------------------------------- settings

type settingsInput struct {
	Action   string       `json:"action,omitempty" jsonschema:"get (default) or set"`
	Settings fit.Settings `json:"settings,omitempty" jsonschema:"fields to change when action=set; omitted fields keep their value"`
}

func (h *fitHandler) settings(ctx context.Context, _ *mcp.CallToolRequest, in settingsInput) (*mcp.CallToolResult, any, error) {
	switch in.Action {
	case "", "get":
		s, err := h.s.Settings()
		if err != nil {
			return failure(err)
		}
		return result(map[string]any{"settings": s, "today": h.s.Today()})
	case "set":
		s, err := h.s.UpdateSettings(in.Settings)
		if err != nil {
			return failure(err)
		}
		return result(map[string]any{"saved": true, "settings": s})
	}
	return failure(fmt.Errorf("action must be get or set"))
}

// ------------------------------------------------------------------- meals

type mealInput struct {
	Date  string         `json:"date,omitempty" jsonschema:"YYYY-MM-DD, default today"`
	Time  string         `json:"time,omitempty" jsonschema:"HH:MM, default now (today) "`
	Meal  string         `json:"meal,omitempty" jsonschema:"cafe da manha, almoco, lanche, jantar, ceia, pre-treino, pos-treino..."`
	Note  string         `json:"note,omitempty"`
	Items []fit.MealItem `json:"items" jsonschema:"one entry per food"`
}

func (h *fitHandler) logMeal(ctx context.Context, _ *mcp.CallToolRequest, in mealInput) (*mcp.CallToolResult, any, error) {
	id, total, err := h.s.LogMeal(in.Date, in.Time, in.Meal, in.Note, in.Items)
	if err != nil {
		return failure(err)
	}
	date, _ := h.s.Day(in.Date)
	v, _, err := h.s.View(date, false)
	if err != nil {
		return failure(err)
	}
	return result(map[string]any{"logged": true, "meal_id": id, "meal_total": total, "date": date, "day_intake": v.Intake,
		"day_targets": v.Targets, "day_remaining": v.Remaining, "meals_today": len(v.Meals)})
}

type foodsInput struct {
	Action string   `json:"action,omitempty" jsonschema:"search (default), save or delete"`
	Query  string   `json:"query,omitempty" jsonschema:"words to search (empty lists all)"`
	Food   fit.Food `json:"food,omitempty" jsonschema:"food to save (action=save); same name overwrites"`
	Name   string   `json:"name,omitempty" jsonschema:"food to delete"`
}

func (h *fitHandler) foods(ctx context.Context, _ *mcp.CallToolRequest, in foodsInput) (*mcp.CallToolResult, any, error) {
	switch in.Action {
	case "", "search":
		f, err := h.s.SearchFoods(in.Query)
		if err != nil {
			return failure(err)
		}
		return result(map[string]any{"foods": f, "count": len(f)})
	case "save":
		f, err := h.s.SaveFood(in.Food)
		if err != nil {
			return failure(err)
		}
		return result(map[string]any{"saved": f})
	case "delete":
		ok, err := h.s.DeleteFood(in.Name)
		if err != nil {
			return failure(err)
		}
		return result(map[string]any{"deleted": ok})
	}
	return failure(fmt.Errorf("action must be search, save or delete"))
}

// ------------------------------------------------------------- supplements

type supplementsInput struct {
	Action          string         `json:"action,omitempty" jsonschema:"list (default), set (add/update by name) or remove (deletes; prefer set active=false to pause)"`
	Supplement      fit.Supplement `json:"supplement,omitempty"`
	Name            string         `json:"name,omitempty" jsonschema:"for remove"`
	IncludeInactive bool           `json:"include_inactive,omitempty"`
}

func (h *fitHandler) supplements(ctx context.Context, _ *mcp.CallToolRequest, in supplementsInput) (*mcp.CallToolResult, any, error) {
	switch in.Action {
	case "", "list":
		l, err := h.s.Supplements(!in.IncludeInactive)
		if err != nil {
			return failure(err)
		}
		return result(map[string]any{"stack": l})
	case "set":
		p, err := h.s.SetSupplement(in.Supplement)
		if err != nil {
			return failure(err)
		}
		return result(map[string]any{"saved": p})
	case "remove":
		ok, err := h.s.RemoveSupplement(in.Name)
		if err != nil {
			return failure(err)
		}
		return result(map[string]any{"removed": ok})
	}
	return failure(fmt.Errorf("action must be list, set or remove"))
}

type doseInput struct {
	Date   string     `json:"date,omitempty"`
	Time   string     `json:"time,omitempty"`
	Timing string     `json:"timing,omitempty" jsonschema:"log every active stack item whose timing contains this, e.g. 'manhã'"`
	Doses  []fit.Dose `json:"doses,omitempty" jsonschema:"individual doses (dose/unit default to the stack values)"`
}

func (h *fitHandler) logSupplement(ctx context.Context, _ *mcp.CallToolRequest, in doseInput) (*mcp.CallToolResult, any, error) {
	logged, err := h.s.LogDoses(in.Date, in.Time, in.Timing, in.Doses)
	if err != nil {
		return failure(err)
	}
	date, _ := h.s.Day(in.Date)
	v, _, err := h.s.View(date, false)
	if err != nil {
		return failure(err)
	}
	return result(map[string]any{"logged": logged, "date": date, "stack_today": v.Supplements})
}

// ---------------------------------------------------------------- strength

func (h *fitHandler) logStrength(ctx context.Context, _ *mcp.CallToolRequest, in fit.Session) (*mcp.CallToolResult, any, error) {
	date, err := h.s.Day(in.Date)
	if err != nil {
		return failure(err)
	}
	known, err := h.s.Exercises()
	if err != nil {
		return failure(err)
	}
	knownSet := map[string]bool{}
	for _, k := range known {
		knownSet[strings.ToLower(k.Name)] = true
	}
	in.Date = date
	id, err := h.s.LogSession(in)
	if err != nil {
		return failure(err)
	}
	var exs []map[string]any
	for _, ex := range in.Exercises {
		name := strings.Join(strings.Fields(ex.Exercise), " ")
		sum := fit.Summarise(ex.Sets)
		e := map[string]any{"exercise": name, "today": sum}
		if !knownSet[strings.ToLower(name)] {
			e["new_exercise"] = true
			if sim := similarNames(name, known); len(sim) > 0 {
				e["similar_existing_names"] = sim
				e["hint"] = "If this is the same movement, call fit_exercise_history with rename_to to merge names."
			}
		}
		if prev, err := h.s.ExerciseSessions(name, date, 1); err == nil && len(prev) > 0 && len(prev[0].Exercises) > 0 {
			ps := fit.Summarise(prev[0].Exercises[0].Sets)
			e["previous"] = map[string]any{"date": prev[0].Date, "summary": ps}
			if ps.BestE1RM > 0 && sum.BestE1RM > 0 {
				e["e1rm_change_kg"] = math.Round((sum.BestE1RM-ps.BestE1RM)*10) / 10
			}
		}
		if best := h.s.BestE1RMBefore(name, date); best > 0 && sum.BestE1RM > best {
			e["personal_record"] = map[string]any{"e1rm_kg": sum.BestE1RM, "previous_best_kg": best}
		}
		exs = append(exs, e)
	}
	return result(map[string]any{"logged": true, "session_id": id, "date": date, "exercises": exs})
}

func similarNames(name string, known []fit.ExerciseInfo) []string {
	ws := strings.Fields(strings.ToLower(name))
	var out []string
	for _, k := range known {
		kl := strings.ToLower(k.Name)
		for _, w := range ws {
			if len(w) >= 4 && strings.Contains(kl, w) {
				out = append(out, k.Name)
				break
			}
		}
	}
	if len(out) > 8 {
		out = out[:8]
	}
	return out
}

type historyInput struct {
	Exercise string `json:"exercise,omitempty" jsonschema:"exercise name as logged; empty lists every logged exercise"`
	Limit    int    `json:"limit,omitempty" jsonschema:"sessions to return, newest first (default 6)"`
	RenameTo string `json:"rename_to,omitempty" jsonschema:"merge this exercise's history into another name"`
	Muscle   string `json:"muscle,omitempty" jsonschema:"set the muscle group while renaming"`
}

func (h *fitHandler) exerciseHistory(ctx context.Context, _ *mcp.CallToolRequest, in historyInput) (*mcp.CallToolResult, any, error) {
	if strings.TrimSpace(in.Exercise) == "" {
		l, err := h.s.Exercises()
		if err != nil {
			return failure(err)
		}
		return result(map[string]any{"exercises": l})
	}
	if in.RenameTo != "" {
		n, err := h.s.RenameExercise(in.Exercise, in.RenameTo, in.Muscle)
		if err != nil {
			return failure(err)
		}
		return result(map[string]any{"renamed": true, "sets_moved": n, "name": in.RenameTo})
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 6
	}
	ss, err := h.s.ExerciseSessions(in.Exercise, "", limit)
	if err != nil {
		return failure(err)
	}
	if len(ss) == 0 {
		known, _ := h.s.Exercises()
		return result(map[string]any{"exercise": in.Exercise, "sessions": []any{}, "similar_existing_names": similarNames(in.Exercise, known)})
	}
	var out []map[string]any
	for _, s := range ss {
		for _, ex := range s.Exercises {
			out = append(out, map[string]any{"date": s.Date, "session": s.Name, "summary": fit.Summarise(ex.Sets), "sets": ex.Sets})
		}
	}
	return result(map[string]any{"exercise": in.Exercise, "all_time_best_e1rm_kg": h.s.BestE1RMBefore(in.Exercise, "9999-12-31"), "sessions": out,
		"note": "e1RM = Epley estimate from sets of 1-12 reps; warm-up sets excluded."})
}

// ------------------------------------------------------------ body/checkin

func (h *fitHandler) logBody(ctx context.Context, _ *mcp.CallToolRequest, in fit.Body) (*mcp.CallToolResult, any, error) {
	b, err := h.s.LogBody(in)
	if err != nil {
		return failure(err)
	}
	from := shift(b.Date, -27)
	rep, err := h.s.Report(from, b.Date)
	if err != nil {
		return failure(err)
	}
	return result(map[string]any{"logged": b, "last_28_days": rep["body"],
		"note": "Daily weight swings 0.5-1.5 kg with water and food; judge the weekly trend."})
}

func (h *fitHandler) logCheckin(ctx context.Context, _ *mcp.CallToolRequest, in fit.Checkin) (*mcp.CallToolResult, any, error) {
	c, err := h.s.LogCheckin(in)
	if err != nil {
		return failure(err)
	}
	v, _, err := h.s.View(c.Date, false)
	if err != nil {
		return failure(err)
	}
	return result(map[string]any{"logged": c, "day_checkin": v.Checkins})
}

type deleteInput struct {
	Kind string `json:"kind" jsonschema:"meal, supplement_dose, strength_session, body or checkin"`
	ID   int64  `json:"id" jsonschema:"id shown by fit_day or by the log tool"`
}

func (h *fitHandler) delete(ctx context.Context, _ *mcp.CallToolRequest, in deleteInput) (*mcp.CallToolResult, any, error) {
	ok, err := h.s.Delete(in.Kind, in.ID)
	if err != nil {
		return failure(err)
	}
	return result(map[string]any{"deleted": ok})
}

// --------------------------------------------------------------- day/report

type dayInput struct {
	Date         string `json:"date,omitempty" jsonschema:"YYYY-MM-DD, default today"`
	IncludeWatch *bool  `json:"include_watch,omitempty" jsonschema:"merge Amazfit data (steps, active kcal, workouts, sleep, readiness). Default true"`
}

func (h *fitHandler) day(ctx context.Context, _ *mcp.CallToolRequest, in dayInput) (*mcp.CallToolResult, any, error) {
	date, err := h.s.Day(in.Date)
	if err != nil {
		return failure(err)
	}
	watch := map[string]any{}
	trainingDay := false
	activeKcal := -1.0
	if h.c != nil && (in.IncludeWatch == nil || *in.IncludeWatch) {
		watch, trainingDay, activeKcal = h.watchDay(date)
	}
	v, _, err := h.s.View(date, trainingDay)
	if err != nil {
		return failure(err)
	}
	out := map[string]any{"date": date, "diary": v}
	if len(watch) > 0 {
		out["watch"] = watch
	}
	if v.BMR != nil && activeKcal >= 0 {
		bmr, _ := toF(v.BMR["kcal"])
		tdee := math.Round(bmr + activeKcal + 0.1*v.Intake.Kcal)
		out["energy_estimate"] = map[string]any{"bmr_kcal": bmr, "watch_active_kcal": activeKcal, "thermic_effect_kcal": math.Round(0.1 * v.Intake.Kcal),
			"expenditure_kcal": tdee, "intake_kcal": v.Intake.Kcal, "balance_kcal": math.Round(v.Intake.Kcal - tdee),
			"note": "Rough: watch calories are estimates and the day may not be fully logged. Prefer adaptive_tdee from fit_report for decisions."}
	}
	return result(out)
}

// watchDay collects the Zepp side of one day; failures are reported, not fatal.
func (h *fitHandler) watchDay(date string) (map[string]any, bool, float64) {
	w := map[string]any{}
	training := false
	active := -1.0
	var errs []string
	if col, err := h.c.BandDataRange(date, date); err != nil {
		errs = append(errs, "daily: "+err.Error())
	} else if len(col.Items) > 0 {
		d := zepp.SummariseDay(col.Items[0])
		for _, k := range []string{"steps", "distance_metres", "calories_kcal"} {
			if v, ok := d[k]; ok {
				w[k] = v
			}
		}
		if s, ok := d["sleep"].(map[string]any); ok {
			sl := map[string]any{}
			for _, k := range []string{"total_asleep_minutes", "deep_minutes", "rem_minutes", "sleep_score", "resting_heart_rate_bpm"} {
				if v, ok := s[k]; ok {
					sl[k] = v
				}
			}
			w["sleep_last_night"] = sl
		}
		if f, ok := toF(d["calories_kcal"]); ok {
			active = f
		}
	}
	if col, err := h.c.EventsV2("DailyHealth", "summary", date, date, 3); err == nil {
		for _, d := range zepp.Within(zepp.DailyHealth(col.Items), date, date) {
			if f, ok := toF(d["active_calories_kcal"]); ok && f > active {
				active = f
			}
			if f, ok := toF(d["active_minutes"]); ok {
				w["active_minutes"] = f
			}
		}
	}
	if active >= 0 {
		w["active_kcal"] = active
	}
	if col, err := h.c.WorkoutHistory(date, date); err != nil {
		errs = append(errs, "workouts: "+err.Error())
	} else {
		var ws []map[string]any
		for _, row := range col.Items {
			wk := zepp.NormaliseWorkout(row, h.c.Location)
			if fmt.Sprint(wk["date"]) != date {
				continue
			}
			s, _ := wk["summary"].(map[string]any)
			item := map[string]any{"sport": wk["sport"], "start": wk["start_local"], "track_id": wk["track_id"]}
			for _, k := range []string{"moving_time_seconds", "calories_kcal", "avg_heart_rate_bpm", "max_heart_rate_bpm", "training_load"} {
				if v, ok := s[k]; ok {
					item[k] = v
				}
			}
			ws = append(ws, item)
		}
		if len(ws) > 0 {
			w["workouts"] = ws
			training = true
		}
	}
	if col, err := h.c.EventsV2("readiness", "watch_score", date, date, 3); err == nil {
		for _, r := range zepp.Within(zepp.Readiness(col.Items, h.c.Location), date, date) {
			for _, k := range []string{"readiness_score", "overnight_hrv_rmssd_ms"} {
				if v, ok := r[k]; ok {
					w[k] = v
				}
			}
		}
	}
	if len(errs) > 0 {
		w["errors"] = errs
		w["note"] = "Watch data unavailable or partial; on a login error do not retry."
	}
	return w, training, active
}

func (h *fitHandler) report(ctx context.Context, _ *mcp.CallToolRequest, in Range) (*mcp.CallToolResult, any, error) {
	to, err := h.s.Day(in.ToDate)
	if err != nil {
		return failure(err)
	}
	from := in.FromDate
	if from == "" {
		from = shift(to, -6)
	}
	if _, err := h.s.Day(from); err != nil {
		return failure(err)
	}
	if from > to {
		return failure(fmt.Errorf("from_date is after to_date"))
	}
	r, err := h.s.Report(from, to)
	if err != nil {
		return failure(err)
	}
	return result(r)
}

// ----------------------------------------------------------------- library

type libSearchInput struct {
	Query     string `json:"query,omitempty" jsonschema:"exercise name or words, Portuguese or English (e.g. 'supino inclinado halter', 'hip thrust')"`
	Muscle    string `json:"muscle,omitempty" jsonschema:"primary muscle: peito, costas, ombros, biceps, triceps, quadriceps, posteriores, gluteos, panturrilhas, abdomen, lombar, trapezio, antebraco, adutores, abdutores (or English)"`
	Equipment string `json:"equipment,omitempty" jsonschema:"barra, halter, cabo, maquina, peso corporal, kettlebell, elastico, barra w (or English)"`
	Level     string `json:"level,omitempty" jsonschema:"iniciante, intermediario, avancado"`
	Category  string `json:"category,omitempty" jsonschema:"strength, stretching, plyometrics, cardio, powerlifting, olympic weightlifting, strongman"`
	Limit     int    `json:"limit,omitempty" jsonschema:"default 15"`
}

func (h *fitHandler) libSearch(ctx context.Context, _ *mcp.CallToolRequest, in libSearchInput) (*mcp.CallToolResult, any, error) {
	hits, translated := h.ex.Search(in.Query, exdb.Filters{Muscle: in.Muscle, Equipment: in.Equipment, Level: in.Level, Category: in.Category}, in.Limit)
	out := map[string]any{"results": hits, "count": len(hits)}
	if in.Query != "" {
		out["searched_as"] = translated
	}
	if len(hits) == 0 {
		out["hint"] = "Try English words (bench press, row, curl), fewer words, or only the muscle/equipment filters."
	}
	return result(out)
}

type libDetailInput struct {
	ID      string `json:"id" jsonschema:"id from lib_exercise_search"`
	Images  *bool  `json:"images,omitempty" jsonschema:"prepare reference images to send (default true)"`
	Animate *bool  `json:"animate,omitempty" jsonschema:"also build an animated GIF start<->end (default true)"`
}

func (h *fitHandler) libDetail(ctx context.Context, _ *mcp.CallToolRequest, in libDetailInput) (*mcp.CallToolResult, any, error) {
	e := h.ex.Get(in.ID)
	if e == nil {
		return failure(fmt.Errorf("unknown exercise id %q; use lib_exercise_search", in.ID))
	}
	out := map[string]any{"id": e.ID, "name": e.Name, "primary_muscles": e.PrimaryMuscles, "secondary_muscles": e.SecondaryMuscles,
		"equipment": e.Equipment, "level": e.Level, "mechanic": e.Mechanic, "force": e.Force, "category": e.Category,
		"instructions_en": e.Instructions}
	if in.Images == nil || *in.Images {
		m, err := h.ex.Images(e, in.Animate == nil || *in.Animate)
		if err != nil {
			out["images_error"] = err.Error()
		} else {
			out["media"] = m
			out["how_to_send"] = "To show it on Telegram put 'MEDIA:<absolute path>' on its own line in your reply: the animated GIF for the movement, or the side-by-side JPG (start | end position)."
		}
	}
	out["source"] = "free-exercise-db (public domain). Translate the instructions to Portuguese for the user."
	return result(out)
}

// ------------------------------------------------------------------ helpers

func shift(date string, days int) string {
	t, err := time.Parse(dateLayout, date)
	if err != nil {
		return date
	}
	return t.AddDate(0, 0, days).Format(dateLayout)
}

// RegisterFit adds the diary tools (and the exercise library when ex != nil).
func RegisterFit(s *mcp.Server, st *fit.Store, c *zepp.Client, ex *exdb.DB) {
	h := &fitHandler{s: st, c: c, ex: ex}
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: ptr(false)}
	rw := &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: ptr(false), OpenWorldHint: ptr(false)}
	tool := func(name, desc string, a *mcp.ToolAnnotations) *mcp.Tool {
		return &mcp.Tool{Name: name, Description: desc, Annotations: a}
	}

	mcp.AddTool(s, tool("fit_settings", "Get or set the coaching profile: sex, birth date, height, goal, weekly weight-change goal, daily nutrition targets (kcal, protein, carbs, fat, fibre, water), diet notes. Needed for BMR and target tracking.", rw), h.settings)
	mcp.AddTool(s, tool("fit_log_meal", "Log a meal (one item per food). Give kcal/macros per item (estimated from text or photo is fine) or name a saved library food with grams/portions for exact values. Returns the meal total and what is left of today's targets.", rw), h.logMeal)
	mcp.AddTool(s, tool("fit_foods", "Personal food library with exact values (labels, recipes, confirmed estimates): search, save (per 100 g or per portion) or delete. Saved foods make repeated meals accurate.", rw), h.foods)
	mcp.AddTool(s, tool("fit_supplements", "The user's supplement stack: list, set (add/update: dose, unit, timing, frequency daily/training_days/as_needed, purpose, active) or remove.", rw), h.supplements)
	mcp.AddTool(s, tool("fit_log_supplement", "Log supplement doses taken: individual doses, or every stack item for a timing (e.g. 'manhã'). Returns today's stack status (taken/pending).", rw), h.logSupplement)
	mcp.AddTool(s, tool("fit_log_strength", "Log a gym session: exercises with sets (reps, kg, RIR, warmup/working). Returns per-exercise volume, top set, e1RM, comparison with the previous session and personal records.", rw), h.logStrength)
	mcp.AddTool(s, tool("fit_exercise_history", "History of one logged exercise (sets, top set, e1RM per session) for progression decisions; empty exercise lists all logged exercises; rename_to merges duplicate names.", rw), h.exerciseHistory)
	mcp.AddTool(s, tool("fit_log_body", "Log body measurements: weight, body fat %, waist, hip, chest, arm, thigh. Returns the 28-day trend.", rw), h.logBody)
	mcp.AddTool(s, tool("fit_log_checkin", "Log a subjective check-in: water drunk (adds up), energy, soreness, stress, hunger, perceived sleep, pain/injury, free notes (illness, alcohol, travel).", rw), h.logCheckin)
	mcp.AddTool(s, tool("fit_delete", "Delete one diary entry by kind and id (fix mistakes or duplicates).", rw), h.delete)
	mcp.AddTool(s, tool("fit_day", "Everything about one day: meals and intake vs targets (remaining), supplement checklist, gym sessions, body, check-ins, plus the watch's steps, active kcal, workouts, sleep and readiness, and an energy-balance estimate. Best call for daily check-ins.", ro), h.day)
	mcp.AddTool(s, tool("fit_report", "Diary report for a period (default last 7 days): average intake vs targets and adherence, supplement adherence, gym sessions, working sets per muscle per week, personal records, weight trend kg/week, measurements, adaptive TDEE (from intake and weight trend), check-in averages.", ro), h.report)
	if ex != nil {
		mcp.AddTool(s, tool("lib_exercise_search", fmt.Sprintf("Search the exercise library (%d exercises, Portuguese or English terms) by name, muscle, equipment, level or category. Use it to pick exercises for a plan.", ex.Count()), ro), h.libSearch)
		mcp.AddTool(s, &mcp.Tool{Name: "lib_exercise_detail", Description: "One library exercise: muscles, equipment, level, step-by-step instructions (English, translate them) and local reference images (start/end photos, side-by-side JPG, animated GIF) to send with MEDIA:<path>. Downloads the photos once.",
			Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: ptr(true)}}, h.libDetail)
	}
}
