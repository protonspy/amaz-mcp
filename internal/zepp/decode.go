package zepp

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// Daily band data: base64 JSON summary, 1 byte/minute HR, 3 bytes/minute activity.
// ---------------------------------------------------------------------------

func decodeBandSummary(encoded string) map[string]any {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return map[string]any{}
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return map[string]any{}
	}
	return m
}

// HRMinutes decodes data_hr: one byte per minute of the local day. 0, 254 and
// 255 mean not worn / no reading and come back as -1, so index == minute.
func HRMinutes(encoded string) []int {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil
	}
	out := make([]int, len(raw))
	for i, b := range raw {
		if b == 0 || b == 254 || b == 255 {
			out[i] = -1
		} else {
			out[i] = int(b)
		}
	}
	return out
}

// HourlySteps sums byte 2 (steps, verified) of each 3-byte activity minute.
func HourlySteps(encoded string) []int {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(raw) == 0 || len(raw)%3 != 0 {
		return nil
	}
	minutes := len(raw) / 3
	hours := make([]int, (minutes+59)/60)
	for i := 0; i < minutes; i++ {
		hours[i/60] += int(raw[i*3+2])
	}
	return hours
}

// Step-stage modes. Names are inferred from cadence (mode 4 ~150 spm = running).
var activityStageModes = map[int]string{1: "light_activity_mode_1", 3: "walking", 4: "running", 7: "light_activity_mode_7"}

// Sleep stage modes.
var sleepStageModes = map[int]string{4: "light", 5: "deep", 7: "awake", 8: "rem"}

func bandTZ(summary map[string]any) *time.Location {
	if v, ok := toFloat(summary["tz"]); ok {
		return time.FixedZone("watch", int(v))
	}
	return time.UTC
}

// SummariseDay turns one band_data row into a flat, unit-labelled day.
func SummariseDay(row map[string]any) map[string]any {
	summary := decodeBandSummary(str(row["summary"]))
	steps := asMap(summary["stp"])
	sleep := asMap(summary["slp"])

	out := map[string]any{"date": str(row["date_time"])}
	put := func(k string, v any) {
		if v != nil {
			out[k] = v
		}
	}
	put("steps", steps["ttl"])
	put("distance_metres", steps["dis"])
	put("calories_kcal", steps["cal"])
	put("step_goal", summary["goal"])
	if stages := asMaps(steps["stage"]); len(stages) > 0 {
		out["activity_periods"] = activityPeriods(stages)
	}
	if hr, ok := toFloat(getPath(summary, "hr", "maxHr", "hr")); ok && hr > 0 {
		out["max_heart_rate_bpm"] = num(hr)
	}
	if len(sleep) > 0 {
		out["sleep"] = SleepBlock(sleep, bandTZ(summary))
	}
	return out
}

func activityPeriods(stages []map[string]any) map[string]any {
	type bucket struct{ minutes, steps, dist, periods float64 }
	by := map[string]*bucket{}
	for _, s := range stages {
		start, ok1 := toFloat(s["start"])
		stop, ok2 := toFloat(s["stop"])
		if !ok1 || !ok2 {
			continue
		}
		mode, _ := toFloat(s["mode"])
		name, ok := activityStageModes[int(mode)]
		if !ok {
			name = fmt.Sprintf("unknown_mode_%d", int(mode))
		}
		b := by[name]
		if b == nil {
			b = &bucket{}
			by[name] = b
		}
		st, _ := toFloat(s["step"])
		d, _ := toFloat(s["dis"])
		b.minutes += stop - start + 1
		b.steps += st
		b.dist += d
		b.periods++
	}
	out := map[string]any{}
	for name, b := range by {
		m := map[string]any{"minutes": num(b.minutes), "steps": num(b.steps), "distance_metres": num(b.dist), "periods": num(b.periods)}
		if b.minutes > 0 {
			m["steps_per_minute"] = round(b.steps/b.minutes, 1)
		}
		out[name] = m
	}
	return out
}

func stageMinutes(v any) map[string]int {
	out := map[string]int{}
	for _, s := range asMaps(v) {
		start, ok1 := toFloat(s["start"])
		stop, ok2 := toFloat(s["stop"])
		if !ok1 || !ok2 {
			continue
		}
		mode, _ := toFloat(s["mode"])
		name, ok := sleepStageModes[int(mode)]
		if !ok {
			name = fmt.Sprintf("unknown_mode_%d", int(mode))
		}
		out[name] += int(stop - start + 1)
	}
	return out
}

func asleepMinutes(m map[string]int) int { return m["light"] + m["deep"] + m["rem"] }

// SleepBlock decodes summary.slp. An unrecorded night is reported as missing,
// never as zeros (a resting HR of 0 is not a low one); naps live in odd_stage.
func SleepBlock(sleep map[string]any, loc *time.Location) map[string]any {
	byMode := stageMinutes(sleep["stage"])
	naps := stageMinutes(sleep["odd_stage"])
	block := map[string]any{}

	recorded := len(byMode) > 0
	for _, f := range []string{"lt", "dp", "dt"} {
		if v, ok := toFloat(sleep[f]); ok && v > 0 {
			recorded = true
		}
	}
	positive := func(k string) any {
		if v, ok := toFloat(sleep[k]); ok && v > 0 {
			return num(v)
		}
		return nil
	}
	set := func(k string, v any) {
		if v != nil {
			block[k] = v
		}
	}
	if recorded {
		asleep := asleepMinutes(byMode)
		set("light_minutes", sleep["lt"])
		set("deep_minutes", sleep["dp"])
		set("rem_minutes", sleep["dt"])
		set("awake_minutes", sleep["wk"])
		if asleep > 0 {
			block["total_asleep_minutes"] = asleep
		}
		set("wake_count", sleep["wc"])
		set("sleep_score", positive("ss"))
		set("resting_heart_rate_bpm", positive("rhr"))
		st, okS := toFloat(sleep["st"])
		ed, okE := toFloat(sleep["ed"])
		if okS && okE && st > 0 && ed > st {
			block["start_local"] = time.Unix(int64(st), 0).In(loc).Format("2006-01-02T15:04")
			block["end_local"] = time.Unix(int64(ed), 0).In(loc).Format("2006-01-02T15:04")
			block["sleep_window_minutes"] = int((ed - st) / 60)
			if lat, ok := toFloat(sleep["is"]); ok && lat >= 0 {
				block["sleep_latency_minutes"] = num(lat)
			}
			obt, ok1 := toFloat(sleep["obt"])
			ebt, ok2 := toFloat(sleep["ebt"])
			if ok1 && ok2 && ebt > obt {
				// obt/ebt are minutes from local midnight of the wake-up date.
				wake := time.Unix(int64(ed), 0).In(loc)
				midnight := time.Date(wake.Year(), wake.Month(), wake.Day(), 0, 0, 0, 0, loc)
				block["in_bed_local"] = midnight.Add(time.Duration(obt) * time.Minute).Format("2006-01-02T15:04")
				block["out_of_bed_local"] = midnight.Add(time.Duration(ebt) * time.Minute).Format("2006-01-02T15:04")
				inBed := ebt - obt
				block["time_in_bed_minutes"] = num(inBed)
				if asleep > 0 {
					block["sleep_efficiency_percent"] = round(float64(asleep)/inBed*100, 1)
				}
			}
		}
	} else {
		block["main_sleep_recorded"] = false
		block["note"] = "No main sleep recorded for this date (all fields zero). This is missing data, not a night without sleep."
	}
	if len(naps) > 0 {
		block["naps"] = map[string]any{
			"nap_count":            len(asMaps(sleep["odd_stage"])),
			"total_asleep_minutes": asleepMinutes(naps),
			"stage_minutes":        naps,
		}
	}
	return block
}

// ---------------------------------------------------------------------------
// Workout detail payload.
// ---------------------------------------------------------------------------

type streamSpec struct {
	delta bool
	unit  string
	scale float64
}

// Delta vs absolute is per field; the wrong one yields plausible nonsense.
var streamSpecs = map[string]streamSpec{
	"heart_rate":      {true, "bpm", 1},
	"temperature":     {true, "celsius", 1},
	"currentDistance": {false, "metres", 0.01},
	"speed":           {false, "metres_per_second", 1},
}

func parsePairs(packed string) ([][2]float64, bool) {
	var out [][2]float64
	for _, chunk := range strings.Split(strings.TrimRight(strings.TrimSpace(packed), ";"), ";") {
		if chunk == "" {
			continue
		}
		parts := strings.Split(chunk, ",")
		if len(parts) != 2 {
			return nil, false
		}
		t, err1 := strconv.ParseFloat(parts[0], 64)
		v, err2 := strconv.ParseFloat(parts[1], 64)
		if err1 != nil || err2 != nil {
			return nil, false
		}
		out = append(out, [2]float64{t, v})
	}
	return out, true
}

// DecodeStream returns summary stats plus a series downsampled to bucketSec
// (0 = no series). Unknown streams are listed, never guessed at.
func DecodeStream(name, packed string, bucketSec int) map[string]any {
	spec, known := streamSpecs[name]
	pairs, ok := parsePairs(packed)
	if !known || !ok {
		return map[string]any{"name": name, "note": "stream not decoded (unknown encoding)"}
	}
	elapsed, running := 0.0, 0.0
	var times, values []float64
	for _, p := range pairs {
		elapsed += p[0]
		if spec.delta {
			running += p[1]
		} else {
			running = p[1]
		}
		v := running * spec.scale
		if _, ok := clean(v, "default"); !ok {
			continue
		}
		times = append(times, elapsed)
		values = append(values, v)
	}
	out := map[string]any{"name": name, "unit": spec.unit, "sample_count": len(values)}
	if len(times) > 0 {
		out["duration_seconds"] = num(times[len(times)-1])
	}
	for k, v := range Stats(values) {
		out[k] = v
	}
	if bucketSec > 0 && len(values) > 0 {
		var series []map[string]any
		start, sum, n := 0.0, 0.0, 0
		flush := func() {
			if n > 0 {
				series = append(series, map[string]any{"t_seconds": num(start), "avg": round(sum/float64(n), 1)})
			}
		}
		for i, t := range times {
			if t >= start+float64(bucketSec) {
				flush()
				start = float64(int(t) / bucketSec * bucketSec)
				sum, n = 0, 0
			}
			sum += values[i]
			n++
		}
		flush()
		out["series_bucket_seconds"] = bucketSec
		out["series"] = series
	}
	return out
}

// DecodeHeartZones decodes heart_range ("seconds,upper_bpm;..."), the time in
// each of the watch's own personalised HR zones.
func DecodeHeartZones(packed string) map[string]any {
	type pair struct{ sec, upper float64 }
	var pairs []pair
	for _, chunk := range strings.Split(strings.TrimRight(strings.TrimSpace(packed), ";"), ";") {
		if chunk == "" {
			continue
		}
		parts := strings.Split(chunk, ",")
		if len(parts) != 2 {
			return nil
		}
		s, e1 := strconv.ParseFloat(parts[0], 64)
		u, e2 := strconv.ParseFloat(parts[1], 64)
		if e1 != nil || e2 != nil {
			return nil
		}
		pairs = append(pairs, pair{s, u})
	}
	total := 0.0
	for _, p := range pairs {
		total += p.sec
	}
	if total == 0 {
		return nil
	}
	var zones []map[string]any
	lower := 0.0
	for i, p := range pairs {
		zones = append(zones, map[string]any{
			"zone": i + 1, "lower_bpm": num(lower), "upper_bpm": num(p.upper),
			"seconds": num(p.sec), "percent": round(p.sec/total*100, 1),
		})
		lower = p.upper
	}
	return map[string]any{"total_seconds": num(total), "zones": zones}
}

func splitRows(packed string) [][]string {
	var rows [][]string
	for _, r := range strings.Split(strings.TrimRight(strings.TrimSpace(packed), ";"), ";") {
		if r != "" {
			rows = append(rows, strings.Split(r, ","))
		}
	}
	return rows
}

func columns(row []string, cols map[int]string) map[string]any {
	rec := map[string]any{}
	for idx, name := range cols {
		if idx < len(row) {
			if v, ok := clean(row[idx], "default"); ok {
				rec[name] = num(v)
			}
		}
	}
	return rec
}

// Column 2 of a split row is a geohash (location) and is never returned.
var splitColumns = map[int]string{0: "split_index", 1: "split_seconds", 4: "avg_heart_rate_bpm", 5: "elapsed_seconds_cumulative", 9: "avg_stride_length_cm", 13: "avg_cadence_spm"}

func DecodeSplits(packed, unit string) map[string]any {
	var splits []map[string]any
	for _, row := range splitRows(packed) {
		rec := columns(row, splitColumns)
		if s, ok := toFloat(rec["split_seconds"]); ok && s > 0 {
			rec["pace"] = formatPace(s, unit)
		}
		splits = append(splits, rec)
	}
	return map[string]any{"unit": unit, "split_count": len(splits), "splits": splits,
		"note": "split_seconds is verified per split; HR/stride/cadence columns are corroborated less strongly."}
}

var strengthColumns = map[int]string{0: "set_index", 1: "duration_seconds", 4: "avg_heart_rate_bpm", 5: "elapsed_seconds_cumulative", 21: "weight_unit_unverified", 22: "reps", 28: "exercise_code"}

func DecodeStrengthSets(packed string) map[string]any {
	var sets []map[string]any
	total := 0.0
	prevEnd := -1.0
	for _, row := range splitRows(packed) {
		rec := columns(row, strengthColumns)
		end, okE := toFloat(rec["elapsed_seconds_cumulative"])
		dur, okD := toFloat(rec["duration_seconds"])
		if prevEnd >= 0 && okE && okD {
			if rest := end - dur - prevEnd; rest >= 0 {
				rec["rest_before_seconds_derived"] = num(rest)
			}
		}
		if okE {
			prevEnd = end
		}
		if r, ok := toFloat(rec["reps"]); ok {
			total += r
		}
		sets = append(sets, rec)
	}
	return map[string]any{"set_count": len(sets), "total_reps": num(total), "sets": sets,
		"note": "exercise_code is the watch's movement id (no verified name table); weight has no confirmed unit."}
}

var lapColumns = map[int]string{0: "lap_index", 1: "duration_seconds", 2: "distance_metres", 4: "avg_heart_rate_bpm", 5: "elapsed_seconds_cumulative", 9: "pace", 13: "strokes", 14: "swolf"}

func DecodeLaps(packed string) map[string]any {
	var laps []map[string]any
	for _, row := range splitRows(packed) {
		laps = append(laps, columns(row, lapColumns))
	}
	return map[string]any{"lap_count": len(laps), "laps": laps}
}

// DecodePauses: "start_epoch_s,duration_s,-1,-1,kind" per pause.
func DecodePauses(packed string, loc *time.Location) map[string]any {
	var pauses []map[string]any
	total := 0.0
	for _, row := range splitRows(packed) {
		if len(row) < 2 {
			continue
		}
		start, e1 := strconv.ParseFloat(row[0], 64)
		dur, e2 := strconv.ParseFloat(row[1], 64)
		if e1 != nil || e2 != nil {
			continue
		}
		rec := map[string]any{"duration_seconds": num(dur)}
		if start > 0 {
			rec["start_local"] = time.Unix(int64(start), 0).In(loc).Format(time.RFC3339)
		}
		total += dur
		pauses = append(pauses, rec)
	}
	return map[string]any{"pause_count": len(pauses), "total_seconds": num(total), "pauses": pauses}
}

// DecodeDetail splits a workout detail payload into sections. GPS tracks and
// the location-bearing split column are deliberately never returned.
func DecodeDetail(data map[string]any, bucketSec int, loc *time.Location) map[string]any {
	populated := map[string]string{}
	for k, v := range data {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			populated[k] = s
		}
	}
	out := map[string]any{}
	if lap, ok := populated["lap"]; ok {
		if _, strength := populated["strengthAssess"]; strength {
			out["sets"] = DecodeStrengthSets(lap)
		} else {
			out["laps"] = DecodeLaps(lap)
		}
	}
	if s, ok := populated["kilo_pace"]; ok {
		out["splits_km"] = DecodeSplits(s, "km")
	}
	if s, ok := populated["pause"]; ok {
		out["pauses"] = DecodePauses(s, loc)
	}
	streams := map[string]any{}
	for name := range streamSpecs {
		if s, ok := populated[name]; ok {
			streams[name] = DecodeStream(name, s, bucketSec)
		}
	}
	if len(streams) > 0 {
		out["streams"] = streams
	}
	keys := make([]string, 0, len(populated))
	for k := range populated {
		if k != "longitude_latitude" && k != "accuracy" {
			keys = append(keys, k)
		}
	}
	out["available_fields"] = keys
	return out
}
