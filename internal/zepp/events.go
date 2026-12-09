package zepp

import (
	"encoding/json"
	"sort"
	"time"
)

// 255 = not computed (readiness, PAI, Body Charge); 32767 = uncalibrated.
func notComputed(f float64) bool { return f == 255 || f == 32767 }

func eventValue(item map[string]any) map[string]any {
	return asMap(item["value"])
}

func score(v any) (float64, bool) {
	f, ok := toFloat(v)
	if !ok || f < 0 || notComputed(f) {
		return 0, false
	}
	return f, true
}

func sortByDate(out []map[string]any) {
	sort.Slice(out, func(i, j int) bool { return str(out[i]["date"]) < str(out[j]["date"]) })
}

var readinessScores = [][2]string{
	{"rdnsScore", "readiness_score"}, {"hrvScore", "hrv_score"}, {"rhrScore", "resting_hr_score"},
	{"skinTempScore", "skin_temperature_score"}, {"ahiScore", "sleep_breathing_score"},
	{"phyScore", "physical_score"}, {"mentScore", "mental_score"},
}

// Readiness: one record per morning (v2 readiness / watch_score).
func Readiness(items []map[string]any, fallback *time.Location) []map[string]any {
	var out []map[string]any
	for _, item := range items {
		v := eventValue(item)
		loc := zoneFor(v["timezoneId"], fallback)
		dayMs, ok := toFloat(v["timestamp"])
		if !ok {
			if dayMs, ok = toFloat(item["timestamp"]); !ok {
				continue
			}
		}
		rec := map[string]any{"date": localDate(dayMs, loc)}
		for _, p := range readinessScores {
			if s, ok := score(v[p[0]]); ok {
				rec[p[1]] = num(s)
			}
		}
		if s, ok := score(v["sleepHRV"]); ok && s > 0 {
			rec["overnight_hrv_rmssd_ms"] = num(s)
		}
		if s, ok := score(v["sleepRHR"]); ok && s > 0 {
			rec["sleep_resting_hr_bpm"] = num(s)
		}
		if len(rec) > 1 {
			out = append(out, rec)
		}
	}
	sortByDate(out)
	return out
}

// TimedSamples flattens {startTime, samples:[{s: ms offset, <field>: v}]}.
func TimedSamples(items []map[string]any, field string, fallback *time.Location) map[string][]float64 {
	byDay := map[string][]float64{}
	for _, item := range items {
		v := eventValue(item)
		loc := zoneFor(v["timeZone"], fallback)
		start, ok := toFloat(v["startTime"])
		if !ok {
			continue
		}
		for _, s := range asMaps(v["samples"]) {
			off, ok1 := toFloat(s["s"])
			r, ok2 := toFloat(s[field])
			if !ok1 || !ok2 || r <= 0 {
				continue
			}
			d := localDate(start+off, loc)
			byDay[d] = append(byDay[d], r)
		}
	}
	return byDay
}

// PAI: rolling 7-day score; keeps the latest upload per day.
func PAI(items []map[string]any, loc *time.Location) []map[string]any {
	type entry struct {
		uploaded float64
		item     map[string]any
	}
	latest := map[string]entry{}
	for _, item := range items {
		stamp, ok := toFloat(item["time"])
		if !ok {
			if stamp, ok = toFloat(item["timestamp"]); !ok {
				continue
			}
		}
		day := localDate(stamp, loc)
		up, _ := toFloat(item["uploadTimestamp"])
		if e, seen := latest[day]; !seen || up >= e.uploaded {
			latest[day] = entry{up, item}
		}
	}
	var out []map[string]any
	for day, e := range latest {
		rec := map[string]any{"date": day}
		if f, ok := toFloat(e.item["totalPai"]); ok {
			rec["pai_7_day"] = round(f, 1)
		}
		if f, ok := toFloat(e.item["dailyPai"]); ok {
			rec["pai_earned_today"] = round(f, 1)
		}
		if f, ok := toFloat(e.item["restHr"]); ok && f > 0 && !notComputed(f) {
			rec["resting_hr_bpm"] = num(f)
		}
		if f, ok := toFloat(e.item["maxHr"]); ok && f > 0 && !notComputed(f) {
			rec["max_hr_bpm"] = num(f)
		}
		zones := map[string]any{}
		for _, band := range []string{"low", "medium", "high"} {
			z := map[string]any{}
			if f, ok := toFloat(e.item[band+"ZoneMinutes"]); ok {
				z["minutes"] = num(f)
			}
			if f, ok := toFloat(e.item[band+"ZoneLowerLimit"]); ok {
				z["lower_limit_bpm"] = num(f)
			}
			if len(z) > 0 {
				zones[band] = z
			}
		}
		if len(zones) > 0 {
			rec["zones"] = zones
		}
		out = append(out, rec)
	}
	sortByDate(out)
	return out
}

// DailyHealth: daily totals against goals (v2 DailyHealth / summary).
func DailyHealth(items []map[string]any) []map[string]any {
	var out []map[string]any
	fields := [][2]string{
		{"totalSteps", "steps"}, {"stepGoal", "step_goal"},
		{"totalCalories", "active_calories_kcal"}, {"calorieGoal", "calorie_goal_kcal"},
		{"totalBurningDuration", "active_minutes"}, {"burningDurationGoal", "active_minutes_goal"},
	}
	for _, item := range items {
		for _, s := range asMaps(eventValue(item)["samples"]) {
			d := str(s["dateString"])
			if d == "" {
				continue
			}
			rec := map[string]any{"date": d}
			for _, f := range fields {
				if v, ok := toFloat(s[f[0]]); ok {
					rec[f[1]] = num(round(v, 1))
				}
			}
			out = append(out, rec)
		}
	}
	sortByDate(out)
	return out
}

// BodyCharge: per-minute 0-100 energy score, rolled up per day.
func BodyCharge(items []map[string]any, fallback *time.Location) []map[string]any {
	var out []map[string]any
	for _, item := range items {
		v := eventValue(item)
		loc := zoneFor(v["timeZone"], fallback)
		start, ok := toFloat(v["startTime"])
		if !ok {
			continue
		}
		var vals []float64
		for _, s := range asMaps(v["samples"]) {
			t, ok := toFloat(s["total"])
			if !ok || t < 0 || notComputed(t) {
				continue
			}
			vals = append(vals, t)
		}
		if len(vals) == 0 {
			continue
		}
		rec := map[string]any{"date": localDate(start, loc), "first": num(vals[0]), "last": num(vals[len(vals)-1])}
		for k, x := range Stats(vals) {
			rec[k] = x
		}
		out = append(out, rec)
	}
	sortByDate(out)
	return out
}

// ProfileSummary keeps only what Zepp's own calculations use. Names and other
// identifying fields are dropped by design.
func ProfileSummary(data map[string]any) map[string]any {
	out := map[string]any{}
	if h, ok := toFloat(data["height"]); ok && h > 0 {
		out["height_cm"] = num(h)
	}
	if w, ok := toFloat(data["weight_float"]); ok && w > 0 {
		out["weight_kg"] = w
	} else if w, ok := toFloat(data["weight"]); ok && w > 0 {
		out["weight_kg"] = w
	}
	if b, ok := data["birthday"].(string); ok && len(b) >= 7 {
		if t, err := time.Parse("2006-01", b[:7]); err == nil {
			now := time.Now()
			age := now.Year() - t.Year()
			if now.Month() < t.Month() {
				age--
			}
			out["age_years"] = age
		}
	}
	if g, ok := toFloat(data["gender"]); ok {
		out["gender_code_unverified"] = num(g)
	}
	if cfg := asMap(data["config"]); cfg != nil {
		if hand, ok := cfg["wearHand"].(string); ok {
			out["wear_hand"] = hand
		}
	}
	return out
}

// Device records carry the Bluetooth pairing secret, MAC and serial number:
// only allowlisted fields are ever returned.
var deviceFields = map[string]bool{
	"deviceSource": true, "deviceType": true, "productId": true, "productVersion": true, "model": true,
	"brand": true, "firmwareVersion": true, "hardwareVersion": true, "softwareVersion": true,
	"activeStatus": true, "bindingStatus": true, "lastSyncTime": true, "bindingTime": true,
}

func DeviceSummary(payload any) []map[string]any {
	items := asMaps(getPath(payload, "items"))
	if items == nil {
		items = asMaps(getPath(payload, "data"))
	}
	var out []map[string]any
	for _, item := range items {
		kept := map[string]any{}
		for k, v := range item {
			if !deviceFields[k] {
				continue
			}
			switch v.(type) {
			case string, float64, bool, json.Number:
				kept[k] = v
			}
		}
		out = append(out, kept)
	}
	return out
}
