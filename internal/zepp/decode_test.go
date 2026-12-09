package zepp

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"
)

func b64json(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func TestEncryptPayloadRoundTrip(t *testing.T) {
	plain := []byte("emailOrPhone=a%40b.c&password=x")
	enc, err := encryptPayload(plain)
	if err != nil {
		t.Fatal(err)
	}
	if len(enc)%aes.BlockSize != 0 {
		t.Fatalf("ciphertext not block aligned: %d", len(enc))
	}
	block, _ := aes.NewCipher(aesKey)
	dec := make([]byte, len(enc))
	cipher.NewCBCDecrypter(block, aesIV).CryptBlocks(dec, enc)
	pad := int(dec[len(dec)-1])
	if string(dec[:len(dec)-pad]) != string(plain) {
		t.Fatalf("round trip mismatch: %q", dec)
	}
}

func TestHRMinutesSentinels(t *testing.T) {
	enc := base64.StdEncoding.EncodeToString([]byte{0, 60, 254, 255, 120})
	got := HRMinutes(enc)
	want := []int{-1, 60, -1, -1, 120}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("minute %d: got %d want %d", i, got[i], want[i])
		}
	}
}

func TestHourlySteps(t *testing.T) {
	raw := make([]byte, 120*3) // two hours
	raw[2] = 10                // minute 0
	raw[61*3+2] = 7            // minute 61
	got := HourlySteps(base64.StdEncoding.EncodeToString(raw))
	if len(got) != 2 || got[0] != 10 || got[1] != 7 {
		t.Fatalf("got %v", got)
	}
}

func TestSummariseDayWithSleep(t *testing.T) {
	// 23:00 -> 07:00 at UTC-3 (st/ed epoch seconds).
	loc := time.FixedZone("", -3*3600)
	st := time.Date(2026, 12, 6, 23, 0, 0, 0, loc).Unix()
	ed := time.Date(2026, 12, 7, 7, 0, 0, 0, loc).Unix()
	summary := map[string]any{
		"tz":   -10800,
		"goal": 8000,
		"stp": map[string]any{"ttl": 9500, "dis": 7000, "cal": 300,
			"stage": []any{map[string]any{"start": 600, "stop": 629, "mode": 4, "step": 4500, "dis": 4000}}},
		"slp": map[string]any{"st": st, "ed": ed, "lt": 250, "dp": 100, "dt": 90, "wk": 40, "wc": 2, "ss": 82, "rhr": 54,
			"is": 10, "obt": -70, "ebt": 425,
			"stage": []any{
				map[string]any{"start": 0, "stop": 249, "mode": 4},
				map[string]any{"start": 250, "stop": 349, "mode": 5},
				map[string]any{"start": 350, "stop": 439, "mode": 8},
				map[string]any{"start": 440, "stop": 479, "mode": 7},
			}},
	}
	day := SummariseDay(map[string]any{"date_time": "2026-12-07", "summary": b64json(t, summary)})
	if day["steps"].(float64) != 9500 {
		t.Fatalf("steps: %v", day["steps"])
	}
	run := day["activity_periods"].(map[string]any)["running"].(map[string]any)
	if run["minutes"].(int64) != 30 {
		t.Fatalf("running minutes: %v", run["minutes"])
	}
	sleep := day["sleep"].(map[string]any)
	if sleep["total_asleep_minutes"].(int) != 440 {
		t.Fatalf("asleep: %v", sleep["total_asleep_minutes"])
	}
	if sleep["start_local"] != "2026-12-06T23:00" || sleep["end_local"] != "2026-12-07T07:00" {
		t.Fatalf("window: %v %v", sleep["start_local"], sleep["end_local"])
	}
	if sleep["in_bed_local"] != "2026-12-06T22:50" {
		t.Fatalf("in bed: %v", sleep["in_bed_local"])
	}
	if sleep["resting_heart_rate_bpm"].(int64) != 54 || sleep["sleep_score"].(int64) != 82 {
		t.Fatalf("rhr/score: %v", sleep)
	}
}

func TestUnrecordedNightIsMissingNotZero(t *testing.T) {
	summary := map[string]any{"slp": map[string]any{"st": 0, "ed": 0, "lt": 0, "dp": 0, "dt": 0, "rhr": 0, "ss": 0}}
	sleep := SummariseDay(map[string]any{"date_time": "2026-12-07", "summary": b64json(t, summary)})["sleep"].(map[string]any)
	if sleep["main_sleep_recorded"] != false {
		t.Fatalf("expected missing night, got %v", sleep)
	}
	if _, ok := sleep["resting_heart_rate_bpm"]; ok {
		t.Fatal("zero resting HR must not be reported")
	}
}

func TestDecodeHeartZones(t *testing.T) {
	z := DecodeHeartZones("600,120;1200,140;300,160;")
	zones := z["zones"].([]map[string]any)
	if len(zones) != 3 || zones[1]["lower_bpm"].(int64) != 120 || zones[1]["percent"].(float64) != 57.1 {
		t.Fatalf("zones: %v", zones)
	}
}

func TestDecodeStreamDeltaHR(t *testing.T) {
	s := DecodeStream("heart_rate", "0,100;30,10;30,-5;30,5", 60)
	if s["max"].(int64) != 110 || s["min"].(int64) != 100 {
		t.Fatalf("stats: %v", s)
	}
	series := s["series"].([]map[string]any)
	if len(series) != 2 {
		t.Fatalf("series: %v", series)
	}
}

func TestIsEmpty(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{`{"code":1,"data":[]}`, true},
		{`{"data":{"summary":"[]","next":-1}}`, false},
		{`{"data":{"summary":"","next":-1}}`, true},
		{`{"items":[]}`, true},
		{`{"items":[{"a":1}]}`, false},
		{`{"weird":1}`, false},
	}
	for _, c := range cases {
		var v any
		_ = json.Unmarshal([]byte(c.in), &v)
		if got := isEmpty(v); got != c.want {
			t.Errorf("%s: got %v want %v", c.in, got, c.want)
		}
	}
}

func TestNormaliseRun(t *testing.T) {
	row := map[string]any{
		"trackid": "1765090800", "end_time": "1765092600", "type": 1, "source": "run.mifit.huami.com",
		"dis": "5000.0", "exerciseTimeWithMillis": 1500000, "avg_heart_rate": "150", "max_heart_rate": 172,
		"te": 32, "swolf": "-1", "avg_frequency": "-60", "syncedTimezone": "America/Sao_Paulo",
		"heart_range": "300,130;900,150;300,170",
	}
	w := NormaliseWorkout(row, time.UTC)
	if w["sport"] != "outdoor_running" {
		t.Fatalf("sport: %v", w["sport"])
	}
	d := w["derived"].(map[string]any)
	if d["pace"] != "5:00/km" {
		t.Fatalf("pace: %v", d["pace"])
	}
	s := w["summary"].(map[string]any)
	if s["aerobic_training_effect"].(float64) != 3.2 {
		t.Fatalf("te: %v", s["aerobic_training_effect"])
	}
	if _, ok := s["avg_cadence_per_minute"]; ok {
		t.Fatal("-60 cadence sentinel leaked")
	}
	if w["start_local"] != "2025-12-07T04:00:00-03:00" {
		t.Fatalf("start: %v", w["start_local"])
	}
}

func TestParseWorkoutRowsNestedJSON(t *testing.T) {
	var payload any
	_ = json.Unmarshal([]byte(`{"data":{"summary":"[{\"trackid\":\"1\"},{\"trackid\":\"2\"}]","next":-1}}`), &payload)
	if n := len(parseWorkoutRows(payload)); n != 2 {
		t.Fatalf("rows: %d", n)
	}
}

func TestLoginCooldownLatch(t *testing.T) {
	c := &Cache{Dir: t.TempDir()}
	if err := c.checkLoginCooldown(); err != nil {
		t.Fatal(err)
	}
	c.recordLoginFailure("wrong password")
	if err := c.checkLoginCooldown(); err == nil {
		t.Fatal("expected cooldown after a failure")
	}
	c.clearLoginFailure()
	if err := c.checkLoginCooldown(); err != nil {
		t.Fatal(err)
	}
}
