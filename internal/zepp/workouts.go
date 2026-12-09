package zepp

import (
	"encoding/json"
	"strings"
	"time"
)

type sport struct {
	name, family, confidence string
}

// Sport codes. "confirmed"/"corroborated" come from captures; "reported" and
// "catalogued" from other open-source clients (zepp-mcp, Gadgetbridge).
var sports = map[int]sport{
	1: {"outdoor_running", "running", "confirmed"}, 8: {"walking", "walking", "confirmed"},
	9: {"outdoor_cycling", "cycling", "confirmed"}, 14: {"pool_swimming", "swimming", "confirmed"},
	16: {"free_training", "free_training", "confirmed"}, 18: {"football", "team_sport", "confirmed"},
	21: {"rope_skipping", "rope_skipping", "confirmed"}, 22: {"hiking", "hiking", "confirmed"},
	52: {"strength_training", "strength", "confirmed"},
	6:  {"walking", "walking", "corroborated"}, 7: {"trail_running", "running", "corroborated"},
	10: {"indoor_cycling", "cycling", "corroborated"}, 12: {"elliptical", "cardio_machine", "corroborated"},
	23: {"rowing_machine", "cardio_machine", "corroborated"}, 60: {"yoga", "mind_body", "corroborated"},
	92: {"badminton", "racket_sport", "corroborated"},
	11: {"treadmill", "running", "reported"}, 15: {"open_water_swimming", "swimming", "reported"},
	46: {"cross_country_skiing", "winter_sport", "reported"}, 47: {"mountain_biking", "cycling", "reported"},
	141: {"rowing", "water_sport", "reported"}, 192: {"outdoor_running", "running", "reported"},
	211: {"road_cycling", "cycling", "reported"}, 223: {"auto_detected_activity", "other", "reported"},
	224: {"hiking", "hiking", "reported"}, 225: {"rucking", "walking", "reported"},
	13: {"walking_or_rowing", "other", "contested"}, 17: {"tennis_or_jump_rope", "other", "contested"},
	2: {"treadmill", "running", "catalogued"}, 3: {"walking", "walking", "catalogued"},
	4: {"outdoor_cycling", "cycling", "catalogued"}, 5: {"free_training", "free_training", "catalogued"},
	24: {"indoor_fitness", "strength", "catalogued"}, 40: {"indoor_walking", "walking", "catalogued"},
	49: {"hiit", "strength", "catalogued"}, 50: {"core_training", "strength", "catalogued"},
	53: {"stretching", "mind_body", "catalogued"}, 54: {"stair_climber", "cardio_machine", "catalogued"},
	55: {"flexibility", "mind_body", "catalogued"}, 57: {"stepper", "cardio_machine", "catalogued"},
	61: {"pilates", "mind_body", "catalogued"}, 70: {"rock_climbing", "hiking", "catalogued"},
	76: {"dance", "dance", "catalogued"}, 77: {"zumba", "dance", "catalogued"},
	81: {"squash", "racket_sport", "catalogued"}, 85: {"basketball", "team_sport", "catalogued"},
	88: {"volleyball", "team_sport", "catalogued"}, 89: {"table_tennis", "racket_sport", "catalogued"},
	97: {"boxing", "martial_arts", "catalogued"}, 100: {"tai_chi", "mind_body", "catalogued"},
	101: {"muay_thai", "martial_arts", "catalogued"}, 103: {"martial_arts", "martial_arts", "catalogued"},
	104: {"kickboxing", "martial_arts", "catalogued"}, 109: {"aerobics", "dance", "catalogued"},
	130: {"cross_training", "strength", "catalogued"}, 143: {"spinning", "cycling", "catalogued"},
	145: {"wall_ball", "strength", "catalogued"}, 147: {"jujitsu", "martial_arts", "catalogued"},
	164: {"futsal", "team_sport", "catalogued"}, 167: {"battle_rope", "strength", "catalogued"},
	184: {"bouldering", "hiking", "catalogued"}, 191: {"soccer", "team_sport", "catalogued"},
	206: {"e_bike", "cycling", "catalogued"},
}

var familyBlock = map[string]string{
	"running": "foot", "walking": "foot", "cycling": "ride", "swimming": "swim",
	"hiking": "hike", "strength": "strength", "rope_skipping": "rope_skipping",
	"team_sport": "field_sport", "racket_sport": "field_sport",
}

var distanceFamilies = map[string]bool{"running": true, "walking": true, "cycling": true, "swimming": true, "hiking": true}

var sportFields = map[string][]string{
	"foot":          {"lactateThresholdHr", "lactateThresholdPace", "avgEquivPace", "bestEquivPace", "total_step", "avg_pace", "max_pace", "avg_stride_length", "elevationGain", "elevationLoss", "averageGct", "averageVo", "avgVertStrideRatio"},
	"ride":          {"avg_pace", "max_pace", "elevationGain", "elevationLoss", "avg_slope", "max_slope"},
	"swim":          {"swolf", "total_strokes", "total_trips", "swim_pool_length", "avg_distance_per_stroke", "swim_style"},
	"hike":          {"total_step", "avg_pace", "elevationGain", "elevationLoss", "max_altitude", "min_altitude"},
	"strength":      {"total_group", "totalMuscularExertion", "totalCardiacExertion", "totalScore"},
	"field_sport":   {"total_step", "avg_pace"},
	"rope_skipping": {"rope_skipping_count", "numberOfConsecutive", "total_group"},
}

var commonFields = []string{"calorie", "avg_heart_rate", "max_heart_rate", "min_heart_rate", "te", "anaerobic_te", "exercise_load", "rpe", "VO2_max", "avg_frequency", "max_frequency", "average_power", "max_power"}

var fieldFamily = map[string]string{
	"avg_frequency": "frequency", "max_frequency": "frequency",
	"avg_pace": "pace", "max_pace": "pace", "min_pace": "pace",
	"total_step": "count", "total_strokes": "count", "total_trips": "count", "rope_skipping_count": "count", "numberOfConsecutive": "count",
	"max_altitude": "altitude", "min_altitude": "altitude",
	"elevationGain": "elevation", "elevationLoss": "elevation",
	"averageGct": "ratio", "averageVo": "ratio", "avgVertStrideRatio": "ratio",
	"avgEquivPace": "pace", "bestEquivPace": "pace", "lactateThresholdPace": "pace",
}

var renamed = map[string]string{
	"calorie": "calories_kcal", "avg_heart_rate": "avg_heart_rate_bpm", "max_heart_rate": "max_heart_rate_bpm",
	"min_heart_rate": "min_heart_rate_bpm", "avg_frequency": "avg_cadence_per_minute", "max_frequency": "max_cadence_per_minute",
	"lactateThresholdHr": "lactate_threshold_hr_bpm", "lactateThresholdPace": "lactate_threshold_pace_sec_per_km",
	"avgEquivPace": "avg_equivalent_pace_sec_per_km", "bestEquivPace": "best_equivalent_pace_sec_per_km",
	"total_step": "steps", "exercise_load": "training_load",
}

func teBand(v float64) string {
	switch {
	case v < 1:
		return "no effect"
	case v < 2:
		return "minor"
	case v < 3:
		return "maintaining"
	case v < 4:
		return "improving"
	case v < 5:
		return "highly improving"
	}
	return "overreaching"
}

func collect(row map[string]any, names []string) map[string]any {
	out := map[string]any{}
	for _, name := range names {
		v, present := row[name]
		if !present {
			continue
		}
		family := fieldFamily[name]
		if family == "" {
			family = "default"
		}
		f, ok := clean(v, family)
		if !ok {
			if s, isStr := v.(string); isStr && strings.TrimSpace(s) != "" {
				if _, numeric := toFloat(s); !numeric {
					out[name] = s
				}
			}
			continue
		}
		switch name {
		case "elevationGain", "elevationLoss": // centimetres
			out[strings.ToLower(name[:9])+"_"+strings.ToLower(name[9:])+"_metres"] = round(f/100, 2)
		case "avgVertStrideRatio":
			out["vertical_stride_ratio"] = round(f/10, 1)
		case "te", "anaerobic_te": // reported at 10x the displayed value
			key := map[string]string{"te": "aerobic_training_effect", "anaerobic_te": "anaerobic_training_effect"}[name]
			score := round(f*0.1, 1)
			out[key] = score
			out[key+"_band"] = teBand(score)
		default:
			key := renamed[name]
			if key == "" {
				key = name
			}
			out[key] = num(f)
		}
	}
	return out
}

func msSeconds(v any) (float64, bool) {
	f, ok := toFloat(v)
	if !ok || f < 0 {
		return 0, false
	}
	return round(f/1000, 1), true
}

// NormaliseWorkout reduces a ~170-field index row (mostly sentinels for any
// given sport) to a common block plus one sport-specific block.
func NormaliseWorkout(row map[string]any, fallback *time.Location) map[string]any {
	code := -1
	if f, ok := toFloat(row["type"]); ok {
		code = int(f)
	}
	sp, known := sports[code]
	if !known {
		sp = sport{name: "unknown_sport", family: "", confidence: "unknown"}
	}
	loc := zoneFor(row["syncedTimezone"], fallback)

	out := map[string]any{
		"track_id":              str(row["trackid"]),
		"source":                row["source"],
		"sport":                 sp.name,
		"sport_code":            code,
		"sport_name_confidence": sp.confidence,
	}
	start, okS := toFloat(row["trackid"])
	end, okE := toFloat(row["end_time"])
	if okS && start > 0 {
		out["start_local"] = time.Unix(int64(start), 0).In(loc).Format(time.RFC3339)
		out["date"] = time.Unix(int64(start), 0).In(loc).Format(dateLayout)
	}
	if okE && end > 0 {
		out["end_local"] = time.Unix(int64(end), 0).In(loc).Format(time.RFC3339)
	}

	summary := collect(row, commonFields)
	moving, okM := msSeconds(row["exerciseTimeWithMillis"])
	if okM {
		summary["moving_time_seconds"] = moving
	}
	if total, ok := msSeconds(row["totalTimeWithMillis"]); ok {
		summary["total_time_seconds"] = total
	}
	if !okM {
		if rt, ok := clean(row["run_time"], "default"); ok && rt > 0 {
			moving, okM = rt, true
			summary["moving_time_seconds"] = rt
		}
	}
	distance := 0.0
	for _, k := range []string{"highPrecisionDistance", "dis"} {
		if f, ok := toFloat(row[k]); ok && f > 0 {
			distance = round(f, 2)
			break
		}
	}
	if distance > 0 {
		summary["distance_metres"] = distance
	}
	out["summary"] = summary

	if distanceFamilies[sp.family] && distance >= 1 && okM && moving > 0 {
		secPerKm := moving / distance * 1000
		d := map[string]any{"speed_kmh": round(distance/moving*3.6, 2), "method": "derived: distance / moving time"}
		if sp.family == "swimming" {
			d["pace"] = formatPace(secPerKm/10, "100m")
		} else {
			d["pace_sec_per_km"] = round(secPerKm, 1)
			d["pace"] = formatPace(secPerKm, "km")
		}
		out["derived"] = d
	}

	if block := familyBlock[sp.family]; block != "" {
		if detail := collect(row, sportFields[block]); len(detail) > 0 {
			out[block] = detail
		}
		if block == "strength" || block == "rope_skipping" {
			if sets := strengthGroups(row); sets != nil {
				m, _ := out[block].(map[string]any)
				if m == nil {
					m = map[string]any{}
					out[block] = m
				}
				m["sets"] = sets
			}
		}
	}
	if z, ok := row["heart_range"].(string); ok && strings.TrimSpace(z) != "" {
		if zones := DecodeHeartZones(z); zones != nil {
			out["heart_rate_zones"] = zones
		}
	}
	if pb := asMap(row["pb"]); len(pb) > 0 {
		out["personal_bests"] = pb
	}
	return out
}

func strengthGroups(row map[string]any) map[string]any {
	groups, ok := toFloat(row["total_group"])
	if !ok || groups <= 0 {
		return nil
	}
	raw := row["strength_training_group"]
	if s, isStr := raw.(string); isStr {
		var v any
		if json.Unmarshal([]byte(s), &v) != nil {
			return nil
		}
		raw = v
	}
	var sets []map[string]any
	total := 0.0
	for _, e := range asMaps(raw) {
		reps, ok := toFloat(e["count"])
		if !ok || reps <= 0 {
			continue
		}
		item := map[string]any{"reps": num(reps)}
		if c, ok := toFloat(e["actionType"]); ok {
			item["exercise_code"] = num(c)
		}
		total += reps
		sets = append(sets, item)
	}
	if len(sets) == 0 {
		return nil
	}
	out := map[string]any{"sets_recorded": len(sets), "total_reps": num(total), "sets": sets}
	if rest, ok := msSeconds(row["restTimeBetweenGroupsWithMillis"]); ok && rest > 0 {
		out["rest_between_sets_seconds"] = rest
	}
	return out
}

// MatchesSport filters by sport name substring or numeric code.
func MatchesSport(w map[string]any, q string) bool {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return true
	}
	return strings.Contains(strings.ToLower(str(w["sport"])), q) || str(w["sport_code"]) == q
}
