// Package exdb is an offline exercise library: the free-exercise-db dataset
// (public domain, github.com/yuhonas/free-exercise-db) embedded in the binary,
// with Portuguese search terms and on-demand reference images (start/end
// photos, a side-by-side JPEG and an animated GIF) cached on disk.
package exdb

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

//go:embed exercises.json
var raw []byte

const imageBase = "https://raw.githubusercontent.com/yuhonas/free-exercise-db/main/exercises/"

// Exercise mirrors one dataset entry.
type Exercise struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Force            string   `json:"force,omitempty"`
	Level            string   `json:"level,omitempty"`
	Mechanic         string   `json:"mechanic,omitempty"`
	Equipment        string   `json:"equipment,omitempty"`
	PrimaryMuscles   []string `json:"primaryMuscles"`
	SecondaryMuscles []string `json:"secondaryMuscles"`
	Instructions     []string `json:"instructions"`
	Category         string   `json:"category,omitempty"`
	Images           []string `json:"images"`
}

// DB is the loaded library plus the image cache directory.
type DB struct {
	list     []Exercise
	byID     map[string]*Exercise
	CacheDir string
	client   *http.Client
	mu       sync.Mutex
}

func Load(cacheDir string) (*DB, error) {
	var list []Exercise
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	db := &DB{list: list, byID: map[string]*Exercise{}, CacheDir: cacheDir, client: &http.Client{Timeout: 30 * time.Second}}
	for i := range db.list {
		db.byID[strings.ToLower(db.list[i].ID)] = &db.list[i]
	}
	return db, nil
}

func (db *DB) Count() int { return len(db.list) }

func (db *DB) Get(id string) *Exercise { return db.byID[strings.ToLower(strings.TrimSpace(id))] }

// ------------------------------------------------------------------ search

// Portuguese gym vocabulary -> dataset (English) words. Longest phrases first.
var ptPhrases = [][2]string{
	{"supino inclinado", "incline bench press"}, {"supino declinado", "decline bench press"}, {"supino fechado", "close-grip bench press"},
	{"supino reto", "bench press"}, {"supino", "bench press"}, {"agachamento bulgaro", "split squat"}, {"agachamento sumo", "sumo squat"},
	{"agachamento frontal", "front squat"}, {"agachamento livre", "barbell squat"}, {"agachamento hack", "hack squat"}, {"agachamento", "squat"},
	{"levantamento terra", "deadlift"}, {"terra romeno", "romanian deadlift"}, {"terra sumo", "sumo deadlift"}, {"stiff", "stiff-legged deadlift"},
	{"remada curvada", "bent over row"}, {"remada baixa", "seated cable rows"}, {"remada unilateral", "one-arm dumbbell row"}, {"remada cavalinho", "t-bar row"},
	{"remada alta", "upright row"}, {"remada", "row"}, {"puxada frente", "lat pulldown"}, {"puxada alta", "lat pulldown"}, {"puxada", "pulldown"}, {"pulldown", "pulldown"},
	{"barra fixa", "pullups"}, {"rosca direta", "barbell curl"}, {"rosca martelo", "hammer curl"}, {"rosca alternada", "alternate curl"},
	{"rosca scott", "preacher curl"}, {"rosca concentrada", "concentration curl"}, {"rosca punho", "wrist curl"}, {"rosca", "curl"},
	{"triceps testa", "skullcrusher lying triceps"}, {"triceps corda", "triceps pushdown rope"}, {"triceps pulley", "triceps pushdown"},
	{"triceps frances", "triceps extension"}, {"triceps coice", "tricep kickback"}, {"mergulho", "dips"}, {"paralelas", "dips"},
	{"flexao de braco", "push-up"}, {"flexao", "push-up"}, {"crucifixo inverso", "reverse flyes"}, {"crucifixo", "flyes"}, {"voador", "butterfly"},
	{"peck deck", "butterfly"}, {"cross over", "cable crossover"}, {"crossover", "cable crossover"}, {"desenvolvimento", "shoulder press"},
	{"elevacao lateral", "lateral raise"}, {"elevacao frontal", "front raise"}, {"elevacao pelvica", "hip thrust"}, {"elevacao de pernas", "leg raise"},
	{"encolhimento", "shrug"}, {"cadeira extensora", "leg extensions"}, {"extensora", "leg extensions"}, {"mesa flexora", "lying leg curls"},
	{"cadeira flexora", "seated leg curl"}, {"flexora", "leg curl"}, {"cadeira abdutora", "thigh abductor"}, {"abdutora", "thigh abductor"},
	{"cadeira adutora", "thigh adductor"}, {"adutora", "thigh adductor"}, {"panturrilha sentado", "seated calf raise"}, {"panturrilha", "calf raise"},
	{"ponte de gluteo", "glute bridge"}, {"ponte", "bridge"}, {"abdominal", "crunch"}, {"prancha", "plank"}, {"bom dia", "good morning"},
	{"afundo", "lunge"}, {"passada", "walking lunge"}, {"avanco", "lunge"}, {"coice", "kickback"}, {"pullover", "pullover"},
	{"leg press", "leg press"}, {"hack", "hack squat"}, {"burpee", "burpee"}, {"polichinelo", "jumping jacks"}, {"pular corda", "rope jumping"},
	{"alongamento", "stretch"}, {"esteira", "treadmill"}, {"bicicleta", "bicycling"}, {"eliptico", "elliptical"},
	{"halteres", "dumbbell"}, {"halter", "dumbbell"}, {"barra w", "ez-bar"}, {"barra", "barbell"}, {"polia", "cable"}, {"cabo", "cable"},
	{"maquina", "machine"}, {"smith", "smith"}, {"elastico", "band"}, {"inclinado", "incline"}, {"declinado", "decline"}, {"sentado", "seated"},
	{"em pe", "standing"}, {"deitado", "lying"}, {"unilateral", "one-arm single"}, {"frontal", "front"}, {"sumo", "sumo"},
}

// Portuguese muscle names -> dataset muscles.
var ptMuscles = map[string][]string{
	"peito": {"chest"}, "peitoral": {"chest"}, "costas": {"lats", "middle back"}, "dorsal": {"lats"}, "lombar": {"lower back"},
	"ombro": {"shoulders"}, "ombros": {"shoulders"}, "deltoide": {"shoulders"}, "biceps": {"biceps"}, "triceps": {"triceps"},
	"quadriceps": {"quadriceps"}, "coxa": {"quadriceps", "hamstrings"}, "posteriores": {"hamstrings"}, "posterior": {"hamstrings"},
	"isquiotibiais": {"hamstrings"}, "gluteo": {"glutes"}, "gluteos": {"glutes"}, "panturrilha": {"calves"}, "panturrilhas": {"calves"},
	"abdomen": {"abdominals"}, "abdominal": {"abdominals"}, "core": {"abdominals"}, "antebraco": {"forearms"}, "trapezio": {"traps"},
	"adutores": {"adductors"}, "abdutores": {"abductors"}, "pescoco": {"neck"}, "pernas": {"quadriceps", "hamstrings", "glutes", "calves"},
}

var ptEquipment = map[string]string{
	"barra": "barbell", "halter": "dumbbell", "halteres": "dumbbell", "cabo": "cable", "polia": "cable", "maquina": "machine",
	"peso corporal": "body only", "sem equipamento": "body only", "kettlebell": "kettlebells", "elastico": "bands", "barra w": "e-z curl bar",
	"medicine ball": "medicine ball", "bola suica": "exercise ball", "rolo": "foam roll",
}

var ptLevel = map[string]string{"iniciante": "beginner", "intermediario": "intermediate", "avancado": "expert"}

func fold(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, _ := transform.String(t, strings.ToLower(s))
	return strings.Join(strings.Fields(out), " ")
}

var nonWord = regexp.MustCompile(`[^a-z0-9]+`)

func words(s string) []string { return strings.Fields(nonWord.ReplaceAllString(s, " ")) }

// Translate maps a Portuguese query to the dataset's English vocabulary.
func Translate(q string) string {
	q = " " + fold(q) + " "
	for _, p := range ptPhrases {
		q = strings.ReplaceAll(q, " "+p[0]+" ", " "+p[1]+" ")
	}
	return strings.TrimSpace(q)
}

// Filters narrow a search; Portuguese or English values are accepted.
type Filters struct {
	Muscle    string
	Equipment string
	Level     string
	Category  string
}

// Hit is a compact search result.
type Hit struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Primary   []string `json:"primary_muscles"`
	Secondary []string `json:"secondary_muscles,omitempty"`
	Equipment string   `json:"equipment,omitempty"`
	Level     string   `json:"level,omitempty"`
	Mechanic  string   `json:"mechanic,omitempty"`
	Category  string   `json:"category,omitempty"`
	score     float64
}

func (db *DB) Search(query string, f Filters, limit int) ([]Hit, string) {
	hits, q := db.search(query, f, limit, true)
	if len(hits) == 0 {
		hits, q = db.search(query, f, limit, false)
	}
	return hits, q
}

// search ranks the library; strict requires every query word to match.
func (db *DB) search(query string, f Filters, limit int, strict bool) ([]Hit, string) {
	q := Translate(query)
	qw := words(q)
	stop := map[string]bool{"de": true, "do": true, "da": true, "com": true, "no": true, "na": true, "e": true, "the": true, "with": true, "a": true}
	var terms []string
	for _, w := range qw {
		if !stop[w] {
			terms = append(terms, w)
		}
	}
	muscles := map[string]bool{}
	if m := fold(f.Muscle); m != "" {
		if ms, ok := ptMuscles[m]; ok {
			for _, x := range ms {
				muscles[x] = true
			}
		} else {
			muscles[m] = true
		}
	}
	equip := fold(f.Equipment)
	if e, ok := ptEquipment[equip]; ok {
		equip = e
	}
	level := fold(f.Level)
	if l, ok := ptLevel[level]; ok {
		level = l
	}
	cat := fold(f.Category)
	var hits []Hit
	for _, e := range db.list {
		if len(muscles) > 0 && !anyIn(e.PrimaryMuscles, muscles) {
			continue
		}
		if equip != "" && !strings.Contains(strings.ToLower(e.Equipment), equip) {
			continue
		}
		if level != "" && e.Level != level {
			continue
		}
		if cat != "" && !strings.Contains(e.Category, cat) {
			continue
		}
		score := 0.0
		if len(terms) > 0 {
			name := words(fold(e.Name))
			nameSet := map[string]bool{}
			for _, w := range name {
				nameSet[w] = true
			}
			meta := " " + strings.Join(append(append([]string{e.Equipment, e.Category}, e.PrimaryMuscles...), e.SecondaryMuscles...), " ") + " "
			matched := 0
			for _, t := range terms {
				switch {
				case nameSet[t] || nameSet[strings.TrimSuffix(t, "s")] || nameSet[t+"s"]:
					score += 2
					matched++
				case prefixIn(t, name):
					score += 1.5
					matched++
				case strings.Contains(meta, " "+t):
					score += 0.5
					matched++
				}
			}
			if matched == 0 || (strict && matched < len(terms)) || float64(matched) < float64(len(terms))/2 {
				continue
			}
			if strings.Contains(" "+strings.Join(name, " ")+" ", " "+strings.Join(words(q), " ")+" ") {
				score += 3
			}
			score -= float64(len(name)) * 0.05 // prefer the plain variant
		}
		if len(e.Images) > 0 {
			score += 0.1
		}
		if e.Level == "beginner" {
			score += 0.05
		}
		hits = append(hits, Hit{ID: e.ID, Name: e.Name, Primary: e.PrimaryMuscles, Secondary: e.SecondaryMuscles, Equipment: e.Equipment,
			Level: e.Level, Mechanic: e.Mechanic, Category: e.Category, score: score})
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].Name < hits[j].Name
	})
	if limit <= 0 {
		limit = 15
	}
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, q
}

func anyIn(list []string, set map[string]bool) bool {
	for _, x := range list {
		if set[x] {
			return true
		}
	}
	return false
}

func prefixIn(t string, ws []string) bool {
	if len(t) < 4 {
		return false
	}
	for _, w := range ws {
		if strings.HasPrefix(w, t) || (len(w) >= 4 && strings.HasPrefix(t, w)) {
			return true
		}
	}
	return false
}

// ------------------------------------------------------------------ images

// Media are local files ready to send (absolute paths).
type Media struct {
	Frames     []string `json:"frames,omitempty"`
	SideBySide string   `json:"side_by_side_jpg,omitempty"`
	Animation  string   `json:"animation_gif,omitempty"`
}

var safeID = regexp.MustCompile(`^[A-Za-z0-9_\-().,']+$`)

// Images downloads (once) the exercise photos and builds the derived files.
func (db *DB) Images(e *Exercise, animate bool) (*Media, error) {
	if len(e.Images) == 0 {
		return nil, fmt.Errorf("this exercise has no reference images")
	}
	if !safeID.MatchString(e.ID) {
		return nil, fmt.Errorf("unexpected exercise id %q", e.ID)
	}
	db.mu.Lock()
	defer db.mu.Unlock()
	dir, err := filepath.Abs(filepath.Join(db.CacheDir, e.ID))
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	m := &Media{}
	for i, rel := range e.Images {
		if strings.Contains(rel, "..") {
			return nil, fmt.Errorf("bad image path")
		}
		dst := filepath.Join(dir, fmt.Sprintf("%d.jpg", i))
		if _, err := os.Stat(dst); err != nil {
			if err := db.download(imageBase+rel, dst); err != nil {
				return nil, err
			}
		}
		m.Frames = append(m.Frames, dst)
	}
	if len(m.Frames) >= 2 {
		sbs := filepath.Join(dir, "lado_a_lado.jpg")
		if _, err := os.Stat(sbs); err != nil {
			if err := sideBySide(m.Frames[0], m.Frames[1], sbs); err != nil {
				return nil, err
			}
		}
		m.SideBySide = sbs
		if animate {
			gifPath := filepath.Join(dir, "animacao.gif")
			if _, err := os.Stat(gifPath); err != nil {
				if err := animation(m.Frames, gifPath); err != nil {
					return nil, err
				}
			}
			m.Animation = gifPath
		}
	}
	return m, nil
}

func (db *DB) download(url, dst string) error {
	resp, err := db.client.Get(url)
	if err != nil {
		return fmt.Errorf("download image: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("download image: HTTP %d", resp.StatusCode)
	}
	tmp := dst + ".part"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, io.LimitReader(resp.Body, 5<<20)); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}
