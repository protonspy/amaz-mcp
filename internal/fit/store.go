// Package fit is the user's own training/nutrition diary: meals, a personal
// food library, the supplement stack and doses, gym sets, body measurements
// and daily check-ins. It lives in a local SQLite file; nothing here is sent
// to Zepp or anywhere else.
package fit

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure Go driver, no CGO
)

const DateLayout = "2006-01-02"

// Store wraps the diary database. Several MCP processes (gateway, dashboard,
// cron) may open it at once: WAL + busy_timeout serialise the writers.
type Store struct {
	db  *sql.DB
	Loc *time.Location
}

var migrations = []string{
	`CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
	CREATE TABLE meals (id INTEGER PRIMARY KEY, date TEXT NOT NULL, time TEXT, meal TEXT, note TEXT, created_at TEXT NOT NULL);
	CREATE INDEX meals_date ON meals(date);
	CREATE TABLE meal_items (id INTEGER PRIMARY KEY, meal_id INTEGER NOT NULL REFERENCES meals(id) ON DELETE CASCADE,
		name TEXT NOT NULL, quantity TEXT, grams REAL, kcal REAL NOT NULL, protein_g REAL, carbs_g REAL, fat_g REAL, fiber_g REAL, source TEXT);
	CREATE INDEX meal_items_meal ON meal_items(meal_id);
	CREATE TABLE foods (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE COLLATE NOCASE, basis TEXT NOT NULL,
		portion TEXT, grams_per_portion REAL, kcal REAL NOT NULL, protein_g REAL, carbs_g REAL, fat_g REAL, fiber_g REAL, source TEXT, note TEXT, updated_at TEXT NOT NULL);
	CREATE TABLE supplements (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE COLLATE NOCASE, dose REAL, unit TEXT,
		timing TEXT, frequency TEXT NOT NULL DEFAULT 'daily', purpose TEXT, note TEXT, active INTEGER NOT NULL DEFAULT 1, since TEXT NOT NULL);
	CREATE TABLE supplement_doses (id INTEGER PRIMARY KEY, date TEXT NOT NULL, time TEXT, name TEXT NOT NULL COLLATE NOCASE, dose REAL, unit TEXT, note TEXT);
	CREATE INDEX supplement_doses_date ON supplement_doses(date);
	CREATE TABLE exercises (name TEXT PRIMARY KEY COLLATE NOCASE, muscle TEXT);
	CREATE TABLE strength_sessions (id INTEGER PRIMARY KEY, date TEXT NOT NULL, name TEXT, track_id TEXT, duration_min REAL, rpe REAL, note TEXT);
	CREATE INDEX strength_sessions_date ON strength_sessions(date);
	CREATE TABLE strength_sets (id INTEGER PRIMARY KEY, session_id INTEGER NOT NULL REFERENCES strength_sessions(id) ON DELETE CASCADE,
		exercise TEXT NOT NULL COLLATE NOCASE, position INTEGER NOT NULL, set_no INTEGER NOT NULL, reps INTEGER, weight_kg REAL, rir REAL, kind TEXT, note TEXT);
	CREATE INDEX strength_sets_exercise ON strength_sets(exercise);
	CREATE TABLE body (id INTEGER PRIMARY KEY, date TEXT NOT NULL, time TEXT, weight_kg REAL, body_fat_pct REAL, waist_cm REAL, hip_cm REAL,
		chest_cm REAL, arm_cm REAL, thigh_cm REAL, note TEXT);
	CREATE INDEX body_date ON body(date);
	CREATE TABLE checkins (id INTEGER PRIMARY KEY, date TEXT NOT NULL, time TEXT, water_ml REAL, energy REAL, soreness REAL, stress REAL,
		hunger REAL, sleep_quality REAL, pain TEXT, note TEXT);
	CREATE INDEX checkins_date ON checkins(date);`,
}

// Open creates or upgrades the diary at path (parent directory 0700, file 0600).
func Open(path string, loc *time.Location) (*Store, error) {
	if loc == nil {
		loc = time.Local
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600); err == nil {
		f.Close()
	} else {
		return nil, err
	}
	dsn := "file:" + filepath.ToSlash(path) + "?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, Loc: loc}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("fit db %s: %w", path, err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	var v int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	for i := v; i < len(migrations); i++ {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback()
			return err
		}
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// Backup writes a consistent copy of the database to dest (must not exist).
func (s *Store) Backup(dest string) error {
	if _, err := os.Stat(dest); err == nil {
		return fmt.Errorf("%s already exists", dest)
	}
	_, err := s.db.Exec(`VACUUM INTO ?`, dest)
	if err == nil {
		os.Chmod(dest, 0o600)
	}
	return err
}

func (s *Store) Today() string { return time.Now().In(s.Loc).Format(DateLayout) }
func (s *Store) Now() string   { return time.Now().In(s.Loc).Format("15:04") }

// Day validates a YYYY-MM-DD date, defaulting to today.
func (s *Store) Day(d string) (string, error) {
	d = strings.TrimSpace(d)
	if d == "" {
		return s.Today(), nil
	}
	if _, err := time.Parse(DateLayout, d); err != nil {
		return "", fmt.Errorf("date must be YYYY-MM-DD, got %q", d)
	}
	return d, nil
}

// clock validates HH:MM; empty means "now" when date is today, else unknown.
func (s *Store) clock(t, date string) (any, error) {
	t = strings.TrimSpace(t)
	if t == "" {
		if date == s.Today() {
			return s.Now(), nil
		}
		return nil, nil
	}
	if _, err := time.Parse("15:04", t); err != nil {
		return nil, fmt.Errorf("time must be HH:MM, got %q", t)
	}
	return t, nil
}

// ---------------------------------------------------------------- settings

// Targets are daily nutrition goals. Nil means "not set".
type Targets struct {
	Kcal     *float64 `json:"kcal,omitempty" jsonschema:"daily energy target, kcal"`
	ProteinG *float64 `json:"protein_g,omitempty" jsonschema:"daily protein target, grams"`
	CarbsG   *float64 `json:"carbs_g,omitempty" jsonschema:"daily carbohydrate target, grams"`
	FatG     *float64 `json:"fat_g,omitempty" jsonschema:"daily fat target, grams"`
	FiberG   *float64 `json:"fiber_g,omitempty" jsonschema:"daily fibre target, grams"`
	WaterMl  *float64 `json:"water_ml,omitempty" jsonschema:"daily water target, ml"`
}

// Settings is the coaching profile the calculations need.
type Settings struct {
	Sex            string   `json:"sex,omitempty" jsonschema:"male or female (for BMR)"`
	BirthDate      string   `json:"birth_date,omitempty" jsonschema:"YYYY-MM-DD or YYYY-MM (for BMR)"`
	HeightCm       *float64 `json:"height_cm,omitempty" jsonschema:"height in cm"`
	Goal           string   `json:"goal,omitempty" jsonschema:"short goal, e.g. cut, bulk, recomp, maintain, performance"`
	GoalRateKgWeek *float64 `json:"goal_rate_kg_per_week,omitempty" jsonschema:"intended weight change per week (negative = lose), e.g. -0.5"`
	Targets        *Targets `json:"targets,omitempty" jsonschema:"daily nutrition targets"`
	Notes          string   `json:"notes,omitempty" jsonschema:"diet preferences, restrictions, allergies (short)"`
}

func (s *Store) Settings() (Settings, error) {
	var out Settings
	var raw string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key='profile'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal([]byte(raw), &out)
}

// UpdateSettings merges patch into the stored settings (nil/empty fields keep
// their value; nested targets merge field by field).
func (s *Store) UpdateSettings(patch Settings) (Settings, error) {
	cur, err := s.Settings()
	if err != nil {
		return cur, err
	}
	base, _ := toMap(cur)
	p, _ := toMap(patch)
	merge(base, p)
	b, _ := json.Marshal(base)
	var out Settings
	if err := json.Unmarshal(b, &out); err != nil {
		return cur, err
	}
	if out.Sex != "" && out.Sex != "male" && out.Sex != "female" {
		return cur, fmt.Errorf("sex must be male or female")
	}
	b, _ = json.Marshal(out)
	_, err = s.db.Exec(`INSERT INTO settings(key,value) VALUES('profile',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, string(b))
	return out, err
}

func toMap(v any) (map[string]any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	m := map[string]any{}
	return m, json.Unmarshal(b, &m)
}

func merge(dst, src map[string]any) {
	for k, v := range src {
		if sm, ok := v.(map[string]any); ok {
			if dm, ok := dst[k].(map[string]any); ok {
				merge(dm, sm)
				continue
			}
		}
		dst[k] = v
	}
}

// ------------------------------------------------------------------- foods

// Food is a personal library entry with exact values (label, recipe, or a
// value the user confirmed), so repeated foods are not re-estimated.
type Food struct {
	ID              int64    `json:"id,omitempty"`
	Name            string   `json:"name" jsonschema:"unique name, e.g. 'whey Max Titanium' or 'arroz branco cozido'"`
	Basis           string   `json:"basis" jsonschema:"'100g' (values per 100 g) or 'portion' (values per portion)"`
	Portion         string   `json:"portion,omitempty" jsonschema:"portion description, e.g. '1 scoop (30 g)', '1 unidade'"`
	GramsPerPortion *float64 `json:"grams_per_portion,omitempty" jsonschema:"grams in one portion, lets grams and portions convert"`
	Kcal            float64  `json:"kcal" jsonschema:"kcal per basis"`
	ProteinG        *float64 `json:"protein_g,omitempty"`
	CarbsG          *float64 `json:"carbs_g,omitempty"`
	FatG            *float64 `json:"fat_g,omitempty"`
	FiberG          *float64 `json:"fiber_g,omitempty"`
	Source          string   `json:"source,omitempty" jsonschema:"label, TACO, recipe, estimate..."`
	Note            string   `json:"note,omitempty"`
}

func (s *Store) SaveFood(f Food) (Food, error) {
	f.Name = strings.TrimSpace(f.Name)
	if f.Name == "" {
		return f, fmt.Errorf("food name is required")
	}
	if f.Basis != "100g" && f.Basis != "portion" {
		return f, fmt.Errorf("basis must be '100g' or 'portion'")
	}
	if f.Kcal < 0 {
		return f, fmt.Errorf("kcal must be >= 0")
	}
	_, err := s.db.Exec(`INSERT INTO foods(name,basis,portion,grams_per_portion,kcal,protein_g,carbs_g,fat_g,fiber_g,source,note,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(name) DO UPDATE SET basis=excluded.basis, portion=excluded.portion, grams_per_portion=excluded.grams_per_portion,
		kcal=excluded.kcal, protein_g=excluded.protein_g, carbs_g=excluded.carbs_g, fat_g=excluded.fat_g, fiber_g=excluded.fiber_g,
		source=excluded.source, note=excluded.note, updated_at=excluded.updated_at`,
		f.Name, f.Basis, nz(f.Portion), f.GramsPerPortion, f.Kcal, f.ProteinG, f.CarbsG, f.FatG, f.FiberG, nz(f.Source), nz(f.Note), time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return f, err
	}
	got, err := s.Food(f.Name)
	if err != nil || got == nil {
		return f, err
	}
	return *got, nil
}

func (s *Store) Food(name string) (*Food, error) {
	foods, err := s.queryFoods(`WHERE name = ? COLLATE NOCASE`, strings.TrimSpace(name))
	if err != nil || len(foods) == 0 {
		return nil, err
	}
	return &foods[0], nil
}

// SearchFoods matches every word of query (empty = all foods).
func (s *Store) SearchFoods(query string) ([]Food, error) {
	where, args := "", []any{}
	for i, w := range strings.Fields(strings.ToLower(query)) {
		if i == 0 {
			where = "WHERE "
		} else {
			where += " AND "
		}
		where += "lower(name) LIKE ?"
		args = append(args, "%"+w+"%")
	}
	return s.queryFoods(where+" ORDER BY name LIMIT 100", args...)
}

func (s *Store) DeleteFood(name string) (bool, error) {
	r, err := s.db.Exec(`DELETE FROM foods WHERE name = ? COLLATE NOCASE`, strings.TrimSpace(name))
	if err != nil {
		return false, err
	}
	n, _ := r.RowsAffected()
	return n > 0, nil
}

func (s *Store) queryFoods(tail string, args ...any) ([]Food, error) {
	rows, err := s.db.Query(`SELECT id,name,basis,portion,grams_per_portion,kcal,protein_g,carbs_g,fat_g,fiber_g,source,note FROM foods `+tail, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Food
	for rows.Next() {
		var f Food
		var portion, source, note sql.NullString
		if err := rows.Scan(&f.ID, &f.Name, &f.Basis, &portion, &f.GramsPerPortion, &f.Kcal, &f.ProteinG, &f.CarbsG, &f.FatG, &f.FiberG, &source, &note); err != nil {
			return nil, err
		}
		f.Portion, f.Source, f.Note = portion.String, source.String, note.String
		out = append(out, f)
	}
	return out, rows.Err()
}

// ------------------------------------------------------------------- meals

// MealItem is one food in a meal. Either name a library Food (values are then
// computed from grams or portions) or give the values directly.
type MealItem struct {
	Name     string   `json:"name,omitempty" jsonschema:"what was eaten, e.g. 'arroz branco'"`
	Food     string   `json:"food,omitempty" jsonschema:"exact name of a saved library food; values are computed from grams/portions"`
	Quantity string   `json:"quantity,omitempty" jsonschema:"human quantity, e.g. '4 colheres de sopa'"`
	Grams    *float64 `json:"grams,omitempty" jsonschema:"weight in grams (estimated is fine)"`
	Portions *float64 `json:"portions,omitempty" jsonschema:"number of library portions (default 1 for portion-based foods)"`
	Kcal     *float64 `json:"kcal,omitempty" jsonschema:"kcal for this item (required unless food is given)"`
	ProteinG *float64 `json:"protein_g,omitempty"`
	CarbsG   *float64 `json:"carbs_g,omitempty"`
	FatG     *float64 `json:"fat_g,omitempty"`
	FiberG   *float64 `json:"fiber_g,omitempty"`
	Source   string   `json:"source,omitempty" jsonschema:"estimate (default), photo, label, library"`
}

// Macros is a nutrition total.
type Macros struct {
	Kcal     float64 `json:"kcal"`
	ProteinG float64 `json:"protein_g"`
	CarbsG   float64 `json:"carbs_g"`
	FatG     float64 `json:"fat_g"`
	FiberG   float64 `json:"fiber_g"`
}

func (m *Macros) add(o Macros) {
	m.Kcal += o.Kcal
	m.ProteinG += o.ProteinG
	m.CarbsG += o.CarbsG
	m.FatG += o.FatG
	m.FiberG += o.FiberG
}

func (m Macros) Rounded() Macros {
	return Macros{r1(m.Kcal), r1(m.ProteinG), r1(m.CarbsG), r1(m.FatG), r1(m.FiberG)}
}

type resolvedItem struct {
	name, quantity, source string
	grams                  *float64
	m                      Macros
}

func (s *Store) resolveItem(it MealItem) (resolvedItem, error) {
	r := resolvedItem{name: strings.TrimSpace(it.Name), quantity: it.Quantity, source: it.Source, grams: it.Grams}
	if it.Food != "" {
		f, err := s.Food(it.Food)
		if err != nil {
			return r, err
		}
		if f == nil {
			hint := ""
			if similar, _ := s.SearchFoods(firstWord(it.Food)); len(similar) > 0 {
				names := []string{}
				for _, x := range similar[:min(len(similar), 8)] {
					names = append(names, x.Name)
				}
				hint = "; similar saved foods: " + strings.Join(names, ", ")
			}
			return r, fmt.Errorf("food %q is not in the library%s", it.Food, hint)
		}
		var factor float64
		switch {
		case f.Basis == "100g" && it.Grams != nil:
			factor = *it.Grams / 100
		case f.Basis == "100g" && it.Portions != nil && f.GramsPerPortion != nil:
			g := *it.Portions * *f.GramsPerPortion
			r.grams, factor = &g, g/100
		case f.Basis == "100g":
			return r, fmt.Errorf("food %q is per 100 g: give grams", f.Name)
		case it.Portions != nil:
			factor = *it.Portions
			if f.GramsPerPortion != nil {
				g := *it.Portions * *f.GramsPerPortion
				r.grams = &g
			}
		case it.Grams != nil && f.GramsPerPortion != nil && *f.GramsPerPortion > 0:
			factor = *it.Grams / *f.GramsPerPortion
		default:
			factor = 1
			if f.GramsPerPortion != nil {
				g := *f.GramsPerPortion
				r.grams = &g
			}
		}
		if factor <= 0 {
			return r, fmt.Errorf("quantity for %q must be > 0", f.Name)
		}
		r.m = Macros{f.Kcal * factor, val(f.ProteinG) * factor, val(f.CarbsG) * factor, val(f.FatG) * factor, val(f.FiberG) * factor}
		if r.name == "" {
			r.name = f.Name
		}
		if r.source == "" {
			r.source = "library"
		}
		return r, nil
	}
	if r.name == "" {
		return r, fmt.Errorf("each item needs a name (or a library food)")
	}
	if it.Kcal == nil {
		return r, fmt.Errorf("item %q needs kcal (estimate it) or a library food", r.name)
	}
	r.m = Macros{*it.Kcal, val(it.ProteinG), val(it.CarbsG), val(it.FatG), val(it.FiberG)}
	if r.m.Kcal < 0 || r.m.ProteinG < 0 || r.m.CarbsG < 0 || r.m.FatG < 0 || r.m.FiberG < 0 {
		return r, fmt.Errorf("item %q has a negative value", r.name)
	}
	if r.source == "" {
		r.source = "estimate"
	}
	return r, nil
}

// LogMeal stores a meal and returns its id and total.
func (s *Store) LogMeal(date, clock, meal, note string, items []MealItem) (int64, Macros, error) {
	var total Macros
	date, err := s.Day(date)
	if err != nil {
		return 0, total, err
	}
	t, err := s.clock(clock, date)
	if err != nil {
		return 0, total, err
	}
	if len(items) == 0 {
		return 0, total, fmt.Errorf("a meal needs at least one item")
	}
	resolved := make([]resolvedItem, 0, len(items))
	for _, it := range items {
		r, err := s.resolveItem(it)
		if err != nil {
			return 0, total, err
		}
		resolved = append(resolved, r)
		total.add(r.m)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, total, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT INTO meals(date,time,meal,note,created_at) VALUES(?,?,?,?,?)`, date, t, nz(meal), nz(note), time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return 0, total, err
	}
	id, _ := res.LastInsertId()
	for _, r := range resolved {
		if _, err := tx.Exec(`INSERT INTO meal_items(meal_id,name,quantity,grams,kcal,protein_g,carbs_g,fat_g,fiber_g,source) VALUES(?,?,?,?,?,?,?,?,?,?)`,
			id, r.name, nz(r.quantity), r.grams, r1(r.m.Kcal), r1(r.m.ProteinG), r1(r.m.CarbsG), r1(r.m.FatG), r1(r.m.FiberG), r.source); err != nil {
			return 0, total, err
		}
	}
	return id, total.Rounded(), tx.Commit()
}

// Meal is a stored meal with its items.
type Meal struct {
	ID    int64            `json:"id"`
	Date  string           `json:"date"`
	Time  string           `json:"time,omitempty"`
	Meal  string           `json:"meal,omitempty"`
	Note  string           `json:"note,omitempty"`
	Items []map[string]any `json:"items"`
	Total Macros           `json:"total"`
}

func (s *Store) Meals(date string) ([]Meal, error) {
	rows, err := s.db.Query(`SELECT m.id,m.date,m.time,m.meal,m.note,i.name,i.quantity,i.grams,i.kcal,i.protein_g,i.carbs_g,i.fat_g,i.fiber_g,i.source
		FROM meals m JOIN meal_items i ON i.meal_id=m.id WHERE m.date=? ORDER BY m.time, m.id, i.id`, date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Meal
	idx := map[int64]int{}
	for rows.Next() {
		var id int64
		var d string
		var t, meal, note, name, qty, src sql.NullString
		var grams, kcal, p, c, f, fib sql.NullFloat64
		if err := rows.Scan(&id, &d, &t, &meal, &note, &name, &qty, &grams, &kcal, &p, &c, &f, &fib, &src); err != nil {
			return nil, err
		}
		i, ok := idx[id]
		if !ok {
			out = append(out, Meal{ID: id, Date: d, Time: t.String, Meal: meal.String, Note: note.String})
			i = len(out) - 1
			idx[id] = i
		}
		item := map[string]any{"name": name.String, "kcal": kcal.Float64, "protein_g": p.Float64, "carbs_g": c.Float64, "fat_g": f.Float64}
		if fib.Float64 > 0 {
			item["fiber_g"] = fib.Float64
		}
		if qty.String != "" {
			item["quantity"] = qty.String
		}
		if grams.Valid {
			item["grams"] = r1(grams.Float64)
		}
		if src.String != "" && src.String != "estimate" {
			item["source"] = src.String
		}
		out[i].Items = append(out[i].Items, item)
		out[i].Total.add(Macros{kcal.Float64, p.Float64, c.Float64, f.Float64, fib.Float64})
	}
	for i := range out {
		out[i].Total = out[i].Total.Rounded()
	}
	return out, rows.Err()
}

// DailyIntake returns per-day nutrition totals for days with at least one meal.
func (s *Store) DailyIntake(from, to string) (map[string]Macros, error) {
	rows, err := s.db.Query(`SELECT m.date, SUM(i.kcal), SUM(COALESCE(i.protein_g,0)), SUM(COALESCE(i.carbs_g,0)), SUM(COALESCE(i.fat_g,0)), SUM(COALESCE(i.fiber_g,0))
		FROM meals m JOIN meal_items i ON i.meal_id=m.id WHERE m.date BETWEEN ? AND ? GROUP BY m.date`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Macros{}
	for rows.Next() {
		var d string
		var m Macros
		if err := rows.Scan(&d, &m.Kcal, &m.ProteinG, &m.CarbsG, &m.FatG, &m.FiberG); err != nil {
			return nil, err
		}
		out[d] = m.Rounded()
	}
	return out, rows.Err()
}

// ------------------------------------------------------------- supplements

// Supplement is one item of the user's stack.
type Supplement struct {
	Name      string   `json:"name" jsonschema:"e.g. creatina monohidratada"`
	Dose      *float64 `json:"dose,omitempty" jsonschema:"usual dose amount"`
	Unit      string   `json:"unit,omitempty" jsonschema:"g, mg, UI, mcg, caps, scoop..."`
	Timing    string   `json:"timing,omitempty" jsonschema:"when: manhã, almoço, pré-treino, pós-treino, noite..."`
	Frequency string   `json:"frequency,omitempty" jsonschema:"daily (default), training_days, or as_needed"`
	Purpose   string   `json:"purpose,omitempty" jsonschema:"why it is taken"`
	Note      string   `json:"note,omitempty"`
	Active    *bool    `json:"active,omitempty" jsonschema:"false pauses it without deleting history"`
	Since     string   `json:"since,omitempty" jsonschema:"date it entered the stack (set automatically)"`
}

func (s *Store) SetSupplement(p Supplement) (Supplement, error) {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return p, fmt.Errorf("supplement name is required")
	}
	switch p.Frequency {
	case "", "daily", "training_days", "as_needed":
	default:
		return p, fmt.Errorf("frequency must be daily, training_days or as_needed")
	}
	cur, err := s.supplements(`WHERE name = ? COLLATE NOCASE`, p.Name)
	if err != nil {
		return p, err
	}
	if len(cur) == 0 {
		if p.Frequency == "" {
			p.Frequency = "daily"
		}
		if p.Active == nil {
			t := true
			p.Active = &t
		}
		_, err = s.db.Exec(`INSERT INTO supplements(name,dose,unit,timing,frequency,purpose,note,active,since) VALUES(?,?,?,?,?,?,?,?,?)`,
			p.Name, p.Dose, nz(p.Unit), nz(p.Timing), p.Frequency, nz(p.Purpose), nz(p.Note), b2i(*p.Active), s.Today())
	} else {
		c := cur[0]
		if p.Dose != nil {
			c.Dose = p.Dose
		}
		for _, f := range [][2]*string{{&c.Unit, &p.Unit}, {&c.Timing, &p.Timing}, {&c.Frequency, &p.Frequency}, {&c.Purpose, &p.Purpose}, {&c.Note, &p.Note}} {
			if *f[1] != "" {
				*f[0] = *f[1]
			}
		}
		since := c.Since
		if p.Active != nil {
			if *p.Active && !*c.Active {
				since = s.Today() // resumed: adherence counts from today
			}
			c.Active = p.Active
		}
		_, err = s.db.Exec(`UPDATE supplements SET dose=?,unit=?,timing=?,frequency=?,purpose=?,note=?,active=?,since=? WHERE name=? COLLATE NOCASE`,
			c.Dose, nz(c.Unit), nz(c.Timing), c.Frequency, nz(c.Purpose), nz(c.Note), b2i(*c.Active), since, p.Name)
	}
	if err != nil {
		return p, err
	}
	got, err := s.supplements(`WHERE name = ? COLLATE NOCASE`, p.Name)
	if err != nil || len(got) == 0 {
		return p, err
	}
	return got[0], nil
}

func (s *Store) RemoveSupplement(name string) (bool, error) {
	r, err := s.db.Exec(`DELETE FROM supplements WHERE name = ? COLLATE NOCASE`, strings.TrimSpace(name))
	if err != nil {
		return false, err
	}
	n, _ := r.RowsAffected()
	return n > 0, nil
}

func (s *Store) Supplements(activeOnly bool) ([]Supplement, error) {
	if activeOnly {
		return s.supplements(`WHERE active=1 ORDER BY timing, name`)
	}
	return s.supplements(`ORDER BY active DESC, timing, name`)
}

func (s *Store) supplements(tail string, args ...any) ([]Supplement, error) {
	rows, err := s.db.Query(`SELECT name,dose,unit,timing,frequency,purpose,note,active,since FROM supplements `+tail, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Supplement
	for rows.Next() {
		var p Supplement
		var unit, timing, purpose, note sql.NullString
		var active int
		if err := rows.Scan(&p.Name, &p.Dose, &unit, &timing, &p.Frequency, &purpose, &note, &active, &p.Since); err != nil {
			return nil, err
		}
		p.Unit, p.Timing, p.Purpose, p.Note = unit.String, timing.String, purpose.String, note.String
		a := active == 1
		p.Active = &a
		out = append(out, p)
	}
	return out, rows.Err()
}

// Dose is one supplement intake.
type Dose struct {
	ID   int64    `json:"id,omitempty"`
	Name string   `json:"name" jsonschema:"supplement name (stack name if it is in the stack)"`
	Dose *float64 `json:"dose,omitempty" jsonschema:"amount; defaults to the stack dose"`
	Unit string   `json:"unit,omitempty"`
	Time string   `json:"time,omitempty"`
	Note string   `json:"note,omitempty"`
}

// LogDoses records doses; timing (if set) adds every active stack item whose
// timing contains it, e.g. "manhã".
func (s *Store) LogDoses(date, clock, timing string, doses []Dose) ([]Dose, error) {
	date, err := s.Day(date)
	if err != nil {
		return nil, err
	}
	t, err := s.clock(clock, date)
	if err != nil {
		return nil, err
	}
	stack, err := s.Supplements(true)
	if err != nil {
		return nil, err
	}
	byName := map[string]Supplement{}
	for _, p := range stack {
		byName[strings.ToLower(p.Name)] = p
	}
	if timing = strings.ToLower(strings.TrimSpace(timing)); timing != "" {
		found := false
		for _, p := range stack {
			if strings.Contains(strings.ToLower(p.Timing), timing) {
				doses = append(doses, Dose{Name: p.Name})
				found = true
			}
		}
		if !found {
			return nil, fmt.Errorf("no active stack item has timing containing %q", timing)
		}
	}
	if len(doses) == 0 {
		return nil, fmt.Errorf("give doses or a timing")
	}
	var out []Dose
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	for _, d := range doses {
		d.Name = strings.TrimSpace(d.Name)
		if d.Name == "" {
			return nil, fmt.Errorf("dose without a name")
		}
		if p, ok := byName[strings.ToLower(d.Name)]; ok {
			d.Name = p.Name
			if d.Dose == nil {
				d.Dose = p.Dose
			}
			if d.Unit == "" {
				d.Unit = p.Unit
			}
		}
		if t != nil {
			d.Time = t.(string)
		}
		res, err := tx.Exec(`INSERT INTO supplement_doses(date,time,name,dose,unit,note) VALUES(?,?,?,?,?,?)`, date, t, d.Name, d.Dose, nz(d.Unit), nz(d.Note))
		if err != nil {
			return nil, err
		}
		d.ID, _ = res.LastInsertId()
		out = append(out, d)
	}
	return out, tx.Commit()
}

func (s *Store) Doses(from, to string) (map[string][]Dose, error) {
	rows, err := s.db.Query(`SELECT id,date,time,name,dose,unit,note FROM supplement_doses WHERE date BETWEEN ? AND ? ORDER BY date,time,id`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]Dose{}
	for rows.Next() {
		var d Dose
		var date string
		var t, unit, note sql.NullString
		if err := rows.Scan(&d.ID, &date, &t, &d.Name, &d.Dose, &unit, &note); err != nil {
			return nil, err
		}
		d.Time, d.Unit, d.Note = t.String, unit.String, note.String
		out[date] = append(out[date], d)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------- strength

// Set is one set of an exercise.
type Set struct {
	Reps     *int     `json:"reps,omitempty" jsonschema:"repetitions done"`
	WeightKg *float64 `json:"weight_kg,omitempty" jsonschema:"load in kg (total on the bar/machine; 0 or omitted = bodyweight)"`
	RIR      *float64 `json:"rir,omitempty" jsonschema:"reps in reserve (0 = failure)"`
	Kind     string   `json:"kind,omitempty" jsonschema:"working (default), warmup, drop, failure"`
	Note     string   `json:"note,omitempty"`
}

// Exercise groups the sets of one movement in a session.
type Exercise struct {
	Exercise string `json:"exercise" jsonschema:"consistent name, e.g. 'supino reto barra'"`
	Muscle   string `json:"muscle,omitempty" jsonschema:"primary muscle group: peito, costas, ombros, biceps, triceps, quadriceps, posteriores, gluteos, panturrilhas, abdomen, antebraco, corpo_inteiro"`
	Sets     []Set  `json:"sets"`
}

// Session is a gym session.
type Session struct {
	ID          int64      `json:"id,omitempty"`
	Date        string     `json:"date,omitempty"`
	Name        string     `json:"name,omitempty" jsonschema:"e.g. 'Treino A - peito/triceps'"`
	TrackID     string     `json:"track_id,omitempty" jsonschema:"matching watch workout (amaz_list_workouts), if any"`
	DurationMin *float64   `json:"duration_min,omitempty"`
	RPE         *float64   `json:"rpe,omitempty" jsonschema:"session RPE 0-10"`
	Note        string     `json:"note,omitempty"`
	Exercises   []Exercise `json:"exercises"`
}

func (s *Store) LogSession(in Session) (int64, error) {
	date, err := s.Day(in.Date)
	if err != nil {
		return 0, err
	}
	if len(in.Exercises) == 0 {
		return 0, fmt.Errorf("a session needs at least one exercise")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT INTO strength_sessions(date,name,track_id,duration_min,rpe,note) VALUES(?,?,?,?,?,?)`,
		date, nz(in.Name), nz(in.TrackID), in.DurationMin, in.RPE, nz(in.Note))
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	for pos, ex := range in.Exercises {
		name := strings.Join(strings.Fields(ex.Exercise), " ")
		if name == "" {
			return 0, fmt.Errorf("exercise %d has no name", pos+1)
		}
		if len(ex.Sets) == 0 {
			return 0, fmt.Errorf("exercise %q has no sets", name)
		}
		if _, err := tx.Exec(`INSERT INTO exercises(name,muscle) VALUES(?,?) ON CONFLICT(name) DO UPDATE SET muscle=COALESCE(excluded.muscle, exercises.muscle)`,
			name, nz(strings.ToLower(strings.TrimSpace(ex.Muscle)))); err != nil {
			return 0, err
		}
		for i, st := range ex.Sets {
			kind := st.Kind
			if kind == "" {
				kind = "working"
			}
			if _, err := tx.Exec(`INSERT INTO strength_sets(session_id,exercise,position,set_no,reps,weight_kg,rir,kind,note) VALUES(?,?,?,?,?,?,?,?,?)`,
				id, name, pos, i+1, st.Reps, st.WeightKg, st.RIR, kind, nz(st.Note)); err != nil {
				return 0, err
			}
		}
	}
	return id, tx.Commit()
}

// Sessions returns sessions in [from,to] with their sets.
func (s *Store) Sessions(from, to string) ([]Session, error) {
	rows, err := s.db.Query(`SELECT s.id,s.date,s.name,s.track_id,s.duration_min,s.rpe,s.note,x.exercise,COALESCE(e.muscle,''),x.reps,x.weight_kg,x.rir,x.kind,x.note
		FROM strength_sessions s JOIN strength_sets x ON x.session_id=s.id LEFT JOIN exercises e ON e.name=x.exercise
		WHERE s.date BETWEEN ? AND ? ORDER BY s.date, s.id, x.position, x.set_no`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	idx := map[int64]int{}
	for rows.Next() {
		var ss Session
		var name, track, note, kind, setNote sql.NullString
		var ex, muscle string
		var st Set
		if err := rows.Scan(&ss.ID, &ss.Date, &name, &track, &ss.DurationMin, &ss.RPE, &note, &ex, &muscle, &st.Reps, &st.WeightKg, &st.RIR, &kind, &setNote); err != nil {
			return nil, err
		}
		st.Kind, st.Note = kind.String, setNote.String
		i, ok := idx[ss.ID]
		if !ok {
			ss.Name, ss.TrackID, ss.Note = name.String, track.String, note.String
			out = append(out, ss)
			i = len(out) - 1
			idx[ss.ID] = i
		}
		exs := out[i].Exercises
		if n := len(exs); n == 0 || !strings.EqualFold(exs[n-1].Exercise, ex) {
			exs = append(exs, Exercise{Exercise: ex, Muscle: muscle})
		}
		exs[len(exs)-1].Sets = append(exs[len(exs)-1].Sets, st)
		out[i].Exercises = exs
	}
	return out, rows.Err()
}

// ExerciseInfo is a catalog entry with usage stats.
type ExerciseInfo struct {
	Name     string `json:"name"`
	Muscle   string `json:"muscle,omitempty"`
	Sessions int    `json:"sessions"`
	LastDate string `json:"last_date,omitempty"`
}

func (s *Store) Exercises() ([]ExerciseInfo, error) {
	rows, err := s.db.Query(`SELECT e.name, COALESCE(e.muscle,''), COUNT(DISTINCT x.session_id), COALESCE(MAX(s.date),'')
		FROM exercises e LEFT JOIN strength_sets x ON x.exercise=e.name LEFT JOIN strength_sessions s ON s.id=x.session_id
		GROUP BY e.name ORDER BY e.muscle, e.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ExerciseInfo
	for rows.Next() {
		var e ExerciseInfo
		if err := rows.Scan(&e.Name, &e.Muscle, &e.Sessions, &e.LastDate); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ExerciseSessions returns the most recent sessions (newest first) containing
// the exercise, optionally only those strictly before a date.
func (s *Store) ExerciseSessions(exercise, before string, limit int) ([]Session, error) {
	q := `SELECT DISTINCT s.id, s.date FROM strength_sessions s JOIN strength_sets x ON x.session_id=s.id WHERE x.exercise = ? COLLATE NOCASE`
	args := []any{exercise}
	if before != "" {
		q += ` AND s.date < ?`
		args = append(args, before)
	}
	q += ` ORDER BY s.date DESC, s.id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	var ids []int64
	var dates []string
	for rows.Next() {
		var id int64
		var d string
		if err := rows.Scan(&id, &d); err != nil {
			rows.Close()
			return nil, err
		}
		ids, dates = append(ids, id), append(dates, d)
	}
	rows.Close()
	var out []Session
	for i, id := range ids {
		all, err := s.Sessions(dates[i], dates[i])
		if err != nil {
			return nil, err
		}
		for _, ss := range all {
			if ss.ID != id {
				continue
			}
			var keep []Exercise
			for _, ex := range ss.Exercises {
				if strings.EqualFold(ex.Exercise, exercise) {
					keep = append(keep, ex)
				}
			}
			ss.Exercises = keep
			out = append(out, ss)
		}
	}
	return out, nil
}

// RenameExercise merges old into new (fixes inconsistent names).
func (s *Store) RenameExercise(old, new, muscle string) (int64, error) {
	new = strings.Join(strings.Fields(new), " ")
	if new == "" {
		return 0, fmt.Errorf("new name is required")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var m sql.NullString
	tx.QueryRow(`SELECT muscle FROM exercises WHERE name=? COLLATE NOCASE`, old).Scan(&m)
	if muscle == "" {
		muscle = m.String
	}
	if _, err := tx.Exec(`INSERT INTO exercises(name,muscle) VALUES(?,?) ON CONFLICT(name) DO UPDATE SET muscle=COALESCE(excluded.muscle, exercises.muscle)`, new, nz(muscle)); err != nil {
		return 0, err
	}
	r, err := tx.Exec(`UPDATE strength_sets SET exercise=? WHERE exercise=? COLLATE NOCASE`, new, old)
	if err != nil {
		return 0, err
	}
	n, _ := r.RowsAffected()
	if !strings.EqualFold(old, new) {
		if _, err := tx.Exec(`DELETE FROM exercises WHERE name=? COLLATE NOCASE`, old); err != nil {
			return 0, err
		}
	}
	return n, tx.Commit()
}

// -------------------------------------------------------------------- body

// Body is one body-measurement entry; omitted fields were not measured.
type Body struct {
	ID         int64    `json:"id,omitempty"`
	Date       string   `json:"date,omitempty"`
	Time       string   `json:"time,omitempty"`
	WeightKg   *float64 `json:"weight_kg,omitempty"`
	BodyFatPct *float64 `json:"body_fat_pct,omitempty"`
	WaistCm    *float64 `json:"waist_cm,omitempty" jsonschema:"at the navel"`
	HipCm      *float64 `json:"hip_cm,omitempty"`
	ChestCm    *float64 `json:"chest_cm,omitempty"`
	ArmCm      *float64 `json:"arm_cm,omitempty" jsonschema:"flexed arm"`
	ThighCm    *float64 `json:"thigh_cm,omitempty"`
	Note       string   `json:"note,omitempty"`
}

func (s *Store) LogBody(b Body) (Body, error) {
	date, err := s.Day(b.Date)
	if err != nil {
		return b, err
	}
	t, err := s.clock(b.Time, date)
	if err != nil {
		return b, err
	}
	if b.WeightKg == nil && b.BodyFatPct == nil && b.WaistCm == nil && b.HipCm == nil && b.ChestCm == nil && b.ArmCm == nil && b.ThighCm == nil {
		return b, fmt.Errorf("give at least one measurement")
	}
	if b.WeightKg != nil && (*b.WeightKg < 25 || *b.WeightKg > 350) {
		return b, fmt.Errorf("weight_kg %.1f looks wrong", *b.WeightKg)
	}
	res, err := s.db.Exec(`INSERT INTO body(date,time,weight_kg,body_fat_pct,waist_cm,hip_cm,chest_cm,arm_cm,thigh_cm,note) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		date, t, b.WeightKg, b.BodyFatPct, b.WaistCm, b.HipCm, b.ChestCm, b.ArmCm, b.ThighCm, nz(b.Note))
	if err != nil {
		return b, err
	}
	b.ID, _ = res.LastInsertId()
	b.Date = date
	if t != nil {
		b.Time = t.(string)
	}
	return b, nil
}

func (s *Store) BodyEntries(from, to string) ([]Body, error) {
	rows, err := s.db.Query(`SELECT id,date,time,weight_kg,body_fat_pct,waist_cm,hip_cm,chest_cm,arm_cm,thigh_cm,note FROM body WHERE date BETWEEN ? AND ? ORDER BY date,time,id`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Body
	for rows.Next() {
		var b Body
		var t, note sql.NullString
		if err := rows.Scan(&b.ID, &b.Date, &t, &b.WeightKg, &b.BodyFatPct, &b.WaistCm, &b.HipCm, &b.ChestCm, &b.ArmCm, &b.ThighCm, &note); err != nil {
			return nil, err
		}
		b.Time, b.Note = t.String, note.String
		out = append(out, b)
	}
	return out, rows.Err()
}

// LatestWeight is the most recent weight on or before date.
func (s *Store) LatestWeight(date string) (float64, string, bool) {
	var w float64
	var d string
	err := s.db.QueryRow(`SELECT weight_kg, date FROM body WHERE weight_kg IS NOT NULL AND date <= ? ORDER BY date DESC, time DESC, id DESC LIMIT 1`, date).Scan(&w, &d)
	return w, d, err == nil
}

// ---------------------------------------------------------------- checkins

// Checkin is a subjective daily note. Water adds up over the day; the scores
// keep the latest value.
type Checkin struct {
	ID           int64    `json:"id,omitempty"`
	Date         string   `json:"date,omitempty"`
	Time         string   `json:"time,omitempty"`
	WaterMl      *float64 `json:"water_ml,omitempty" jsonschema:"water drunk since the last entry, ml (adds up)"`
	Energy       *float64 `json:"energy,omitempty" jsonschema:"1 (exhausted) to 5 (great)"`
	Soreness     *float64 `json:"soreness,omitempty" jsonschema:"muscle soreness 0 (none) to 10"`
	Stress       *float64 `json:"stress,omitempty" jsonschema:"1 (calm) to 5 (very stressed)"`
	Hunger       *float64 `json:"hunger,omitempty" jsonschema:"1 (not hungry) to 5 (starving)"`
	SleepQuality *float64 `json:"sleep_quality,omitempty" jsonschema:"perceived sleep 1 to 5"`
	Pain         string   `json:"pain,omitempty" jsonschema:"pain/injury description, where and how bad"`
	Note         string   `json:"note,omitempty" jsonschema:"anything else: mood, illness, alcohol, travel, period..."`
}

func (s *Store) LogCheckin(c Checkin) (Checkin, error) {
	date, err := s.Day(c.Date)
	if err != nil {
		return c, err
	}
	t, err := s.clock(c.Time, date)
	if err != nil {
		return c, err
	}
	res, err := s.db.Exec(`INSERT INTO checkins(date,time,water_ml,energy,soreness,stress,hunger,sleep_quality,pain,note) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		date, t, c.WaterMl, c.Energy, c.Soreness, c.Stress, c.Hunger, c.SleepQuality, nz(c.Pain), nz(c.Note))
	if err != nil {
		return c, err
	}
	c.ID, _ = res.LastInsertId()
	c.Date = date
	if t != nil {
		c.Time = t.(string)
	}
	return c, nil
}

func (s *Store) Checkins(from, to string) ([]Checkin, error) {
	rows, err := s.db.Query(`SELECT id,date,time,water_ml,energy,soreness,stress,hunger,sleep_quality,pain,note FROM checkins WHERE date BETWEEN ? AND ? ORDER BY date,time,id`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Checkin
	for rows.Next() {
		var c Checkin
		var t, pain, note sql.NullString
		if err := rows.Scan(&c.ID, &c.Date, &t, &c.WaterMl, &c.Energy, &c.Soreness, &c.Stress, &c.Hunger, &c.SleepQuality, &pain, &note); err != nil {
			return nil, err
		}
		c.Time, c.Pain, c.Note = t.String, pain.String, note.String
		out = append(out, c)
	}
	return out, rows.Err()
}

// ------------------------------------------------------------------ delete

var deletable = map[string]string{
	"meal": "meals", "supplement_dose": "supplement_doses", "strength_session": "strength_sessions", "body": "body", "checkin": "checkins",
}

// Delete removes one entry by kind and id (meal items and sets cascade).
func (s *Store) Delete(kind string, id int64) (bool, error) {
	table, ok := deletable[kind]
	if !ok {
		return false, fmt.Errorf("kind must be one of: meal, supplement_dose, strength_session, body, checkin")
	}
	r, err := s.db.Exec(`DELETE FROM `+table+` WHERE id=?`, id)
	if err != nil {
		return false, err
	}
	n, _ := r.RowsAffected()
	return n > 0, nil
}

// ----------------------------------------------------------------- helpers

func nz(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return strings.TrimSpace(s)
}

func val(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func firstWord(s string) string {
	if f := strings.Fields(s); len(f) > 0 {
		return f[0]
	}
	return s
}
