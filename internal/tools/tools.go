// Package tools exposes the Zepp client as MCP tools.
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/protonspy/amaz-mcp/internal/zepp"
)

const dateLayout = "2006-01-02"

// Range is the date window shared by most tools.
type Range struct {
	FromDate string `json:"from_date,omitempty" jsonschema:"first day, YYYY-MM-DD (local). Default: 7 days ago (30 for workouts)"`
	ToDate   string `json:"to_date,omitempty" jsonschema:"last day inclusive, YYYY-MM-DD (local). Default: today"`
}

type handler struct{ c *zepp.Client }

func (h *handler) today() time.Time { return time.Now().In(h.c.Location) }

func (h *handler) resolve(r Range, defaultDays int) (string, string, error) {
	to := r.ToDate
	if to == "" {
		to = h.today().Format(dateLayout)
	}
	toT, err := time.Parse(dateLayout, to)
	if err != nil {
		return "", "", fmt.Errorf("to_date must be YYYY-MM-DD: %w", err)
	}
	from := r.FromDate
	if from == "" {
		from = toT.AddDate(0, 0, -defaultDays).Format(dateLayout)
	}
	fromT, err := time.Parse(dateLayout, from)
	if err != nil {
		return "", "", fmt.Errorf("from_date must be YYYY-MM-DD: %w", err)
	}
	if fromT.After(toT) {
		return "", "", fmt.Errorf("from_date %s is after to_date %s", from, to)
	}
	if toT.Sub(fromT) > 3*366*24*time.Hour {
		return "", "", fmt.Errorf("range too large (max ~3 years)")
	}
	return from, to, nil
}

func result(v any) (*mcp.CallToolResult, any, error) {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return nil, nil, err
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}}, nil, nil
}

func failure(err error) (*mcp.CallToolResult, any, error) {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}}}, nil, nil
}

func hrStats(minutes []int) map[string]any {
	var vals []float64
	for _, v := range minutes {
		if v > 0 {
			vals = append(vals, float64(v))
		}
	}
	s := zepp.Stats(vals)
	if s == nil {
		return nil
	}
	s["minutes_with_reading"] = s["count"]
	delete(s, "count")
	return s
}

// ---------------------------------------------------------------------------

type noInput struct{}

func (h *handler) authStatus(ctx context.Context, _ *mcp.CallToolRequest, _ noInput) (*mcp.CallToolResult, any, error) {
	cred, err := h.c.Credential()
	if err != nil {
		return result(map[string]any{"logged_in": false, "error": err.Error()})
	}
	return result(map[string]any{
		"logged_in":        true,
		"region_host":      cred.RegionHost,
		"country_code":     cred.CountryCode,
		"token_expires_at": cred.ExpiryTime().Format(time.RFC3339),
		"timezone":         h.c.Location.String(),
	})
}

type dailyInput struct {
	Range
	IncludeHourlySteps bool `json:"include_hourly_steps,omitempty" jsonschema:"add 24 per-hour step totals per day"`
}

func (h *handler) dailySummary(ctx context.Context, _ *mcp.CallToolRequest, in dailyInput) (*mcp.CallToolResult, any, error) {
	from, to, err := h.resolve(in.Range, 7)
	if err != nil {
		return failure(err)
	}
	col, err := h.c.BandDataRange(from, to)
	if err != nil {
		return failure(err)
	}
	var days []map[string]any
	var steps []float64
	for _, row := range col.Items {
		d := zepp.SummariseDay(row)
		delete(d, "sleep") // amaz_sleep covers it in full
		if hr := hrStats(zepp.HRMinutes(fmt.Sprint(row["data_hr"]))); hr != nil {
			d["heart_rate"] = hr
		}
		if in.IncludeHourlySteps {
			if hs := zepp.HourlySteps(fmt.Sprint(row["data"])); hs != nil {
				d["hourly_steps"] = hs
			}
		}
		if s, ok := d["steps"].(float64); ok {
			steps = append(steps, s)
		}
		days = append(days, d)
	}
	return result(map[string]any{"from_date": from, "to_date": to, "coverage": col.Coverage(), "steps_stats": zepp.Stats(steps), "days": days})
}

func (h *handler) sleep(ctx context.Context, _ *mcp.CallToolRequest, in Range) (*mcp.CallToolResult, any, error) {
	from, to, err := h.resolve(in, 7)
	if err != nil {
		return failure(err)
	}
	col, err := h.c.BandDataRange(from, to)
	if err != nil {
		return failure(err)
	}
	var nights []map[string]any
	agg := map[string][]float64{}
	for _, row := range col.Items {
		d := zepp.SummariseDay(row)
		s, _ := d["sleep"].(map[string]any)
		if s == nil {
			continue
		}
		nights = append(nights, map[string]any{"wake_date": d["date"], "sleep": s})
		for _, k := range []string{"total_asleep_minutes", "deep_minutes", "rem_minutes", "sleep_score", "resting_heart_rate_bpm", "sleep_efficiency_percent"} {
			if f, ok := toF(s[k]); ok && f > 0 {
				agg[k] = append(agg[k], f)
			}
		}
	}
	averages := map[string]any{}
	for k, v := range agg {
		averages[k] = zepp.Stats(v)
	}
	return result(map[string]any{"from_date": from, "to_date": to, "coverage": col.Coverage(), "averages": averages, "nights": nights,
		"note": "Each night is listed under the date you woke up."})
}

type hrInput struct {
	Date              string `json:"date,omitempty" jsonschema:"day, YYYY-MM-DD (local). Default: today"`
	ResolutionMinutes int    `json:"resolution_minutes,omitempty" jsonschema:"bucket size for the averaged series (default 15; 0 = no series)"`
}

func (h *handler) heartRate(ctx context.Context, _ *mcp.CallToolRequest, in hrInput) (*mcp.CallToolResult, any, error) {
	day := in.Date
	if day == "" {
		day = h.today().Format(dateLayout)
	}
	if _, err := time.Parse(dateLayout, day); err != nil {
		return failure(fmt.Errorf("date must be YYYY-MM-DD"))
	}
	col, err := h.c.BandDataRange(day, day)
	if err != nil {
		return failure(err)
	}
	if len(col.Items) == 0 {
		return result(map[string]any{"date": day, "coverage": col.Coverage(), "note": "no band data for this day"})
	}
	minutes := zepp.HRMinutes(fmt.Sprint(col.Items[0]["data_hr"]))
	out := map[string]any{"date": day, "coverage": col.Coverage(), "stats": hrStats(minutes)}
	res := in.ResolutionMinutes
	if res == 0 {
		res = 15
	}
	if in.ResolutionMinutes >= 0 && res > 0 {
		var series []map[string]any
		for start := 0; start < len(minutes); start += res {
			sum, n, hi := 0, 0, 0
			for _, v := range minutes[start:min(start+res, len(minutes))] {
				if v > 0 {
					sum += v
					n++
					hi = max(hi, v)
				}
			}
			if n > 0 {
				series = append(series, map[string]any{"time": fmt.Sprintf("%02d:%02d", start/60, start%60), "avg": int(math.Round(float64(sum) / float64(n))), "max": hi})
			}
		}
		out["resolution_minutes"] = res
		out["series"] = series
	}
	if s, ok := zepp.SummariseDay(col.Items[0])["sleep"].(map[string]any); ok {
		if rhr, ok := s["resting_heart_rate_bpm"]; ok {
			out["resting_heart_rate_bpm"] = rhr
		}
	}
	return result(out)
}

type workoutsInput struct {
	Range
	Sport string `json:"sport,omitempty" jsonschema:"filter by sport name substring (e.g. running, strength) or numeric code"`
	Limit int    `json:"limit,omitempty" jsonschema:"max workouts returned, newest first (default 50)"`
}

func (h *handler) listWorkouts(ctx context.Context, _ *mcp.CallToolRequest, in workoutsInput) (*mcp.CallToolResult, any, error) {
	from, to, err := h.resolve(in.Range, 30)
	if err != nil {
		return failure(err)
	}
	col, err := h.c.WorkoutHistory(from, to)
	if err != nil {
		return failure(err)
	}
	var list []map[string]any
	for _, row := range col.Items {
		w := zepp.NormaliseWorkout(row, h.c.Location)
		if d := fmt.Sprint(w["date"]); d < from || d > to {
			continue
		}
		if zepp.MatchesSport(w, in.Sport) {
			list = append(list, w)
		}
	}
	sort.Slice(list, func(i, j int) bool { return fmt.Sprint(list[i]["start_local"]) > fmt.Sprint(list[j]["start_local"]) })
	totals := map[string]map[string]float64{}
	for _, w := range list {
		sp := fmt.Sprint(w["sport"])
		t := totals[sp]
		if t == nil {
			t = map[string]float64{}
			totals[sp] = t
		}
		t["count"]++
		s, _ := w["summary"].(map[string]any)
		if f, ok := toF(s["moving_time_seconds"]); ok {
			t["moving_minutes"] += f / 60
		}
		if f, ok := toF(s["distance_metres"]); ok {
			t["distance_km"] += f / 1000
		}
		if f, ok := toF(s["calories_kcal"]); ok {
			t["calories_kcal"] += f
		}
	}
	for _, t := range totals {
		for k, v := range t {
			t[k] = math.Round(v*10) / 10
		}
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 50
	}
	truncated := len(list) > limit
	if truncated {
		list = list[:limit]
	}
	return result(map[string]any{"from_date": from, "to_date": to, "coverage": col.Coverage(), "totals_by_sport": totals, "truncated": truncated, "workouts": list})
}

type detailInput struct {
	TrackID       string `json:"track_id" jsonschema:"track_id from amaz_list_workouts"`
	Source        string `json:"source,omitempty" jsonschema:"source from amaz_list_workouts (looked up automatically if omitted)"`
	BucketSeconds int    `json:"series_bucket_seconds,omitempty" jsonschema:"downsample HR/speed series to this many seconds (default 60; -1 = stats only)"`
}

func (h *handler) workoutDetail(ctx context.Context, _ *mcp.CallToolRequest, in detailInput) (*mcp.CallToolResult, any, error) {
	ts, err := strconv.ParseInt(strings.TrimSpace(in.TrackID), 10, 64)
	if err != nil || ts <= 0 {
		return failure(fmt.Errorf("track_id must be the numeric id from amaz_list_workouts"))
	}
	source := in.Source
	var summary map[string]any
	// The track id is the start time: one history lookup around that day
	// gives both the source and the summary row.
	day := time.Unix(ts, 0).In(h.c.Location)
	col, err := h.c.WorkoutHistory(day.AddDate(0, 0, -1).Format(dateLayout), day.AddDate(0, 0, 1).Format(dateLayout))
	if err == nil {
		for _, row := range col.Items {
			if fmt.Sprint(row["trackid"]) == in.TrackID || strconv.FormatInt(ts, 10) == strings.TrimSuffix(fmt.Sprint(row["trackid"]), ".0") {
				summary = zepp.NormaliseWorkout(row, h.c.Location)
				if source == "" {
					source = fmt.Sprint(row["source"])
				}
			}
		}
	}
	if source == "" {
		return failure(fmt.Errorf("could not find workout %s; pass source from amaz_list_workouts", in.TrackID))
	}
	out, err := h.c.WorkoutDetail(in.TrackID, source)
	if err != nil {
		return failure(err)
	}
	if out.Status != "ok" {
		return result(map[string]any{"track_id": in.TrackID, "summary": summary, "detail": out})
	}
	data, _ := out.Data.(map[string]any)
	if inner, ok := data["data"].(map[string]any); ok {
		data = inner
	}
	bucket := in.BucketSeconds
	if bucket == 0 {
		bucket = 60
	}
	if bucket < 0 {
		bucket = 0
	}
	return result(map[string]any{"track_id": in.TrackID, "summary": summary, "detail": zepp.DecodeDetail(data, bucket, h.c.Location),
		"note": "GPS coordinates are never returned."})
}

type metricInput struct {
	Range
	Metric string `json:"metric" jsonschema:"one of: readiness, hrv, resting_heart_rate, pai, daily_goals, body_charge"`
}

func (h *handler) healthMetric(ctx context.Context, _ *mcp.CallToolRequest, in metricInput) (*mcp.CallToolResult, any, error) {
	from, to, err := h.resolve(in.Range, 14)
	if err != nil {
		return failure(err)
	}
	loc := h.c.Location
	var days []map[string]any
	var col *zepp.Collected
	trendKey := ""
	switch in.Metric {
	case "readiness":
		col, err = h.c.EventsV2("readiness", "watch_score", from, to, 20)
		if err == nil {
			days, trendKey = zepp.Readiness(col.Items, loc), "readiness_score"
		}
	case "hrv":
		col, err = h.c.EventsV2("readiness", "watch_score", from, to, 20)
		if err == nil {
			for _, r := range zepp.Readiness(col.Items, loc) {
				if v, ok := r["overnight_hrv_rmssd_ms"]; ok {
					days = append(days, map[string]any{"date": r["date"], "overnight_hrv_rmssd_ms": v})
				}
			}
			trendKey = "overnight_hrv_rmssd_ms"
			var rm *zepp.Collected
			if rm, err = h.c.EventsV2("HRVRMSSD", "real_data", from, to, 20); err == nil {
				byDay := zepp.TimedSamples(rm.Items, "hrv", loc)
				idx := map[string]map[string]any{}
				for _, d := range days {
					idx[fmt.Sprint(d["date"])] = d
				}
				for day, vals := range byDay {
					d := idx[day]
					if d == nil {
						d = map[string]any{"date": day}
						days = append(days, d)
					}
					d["all_day_rmssd_ms_derived"] = zepp.Stats(vals)
				}
			}
		}
	case "resting_heart_rate":
		col, err = h.c.BandDataRange(from, to)
		if err == nil {
			for _, row := range col.Items {
				d := zepp.SummariseDay(row)
				if s, ok := d["sleep"].(map[string]any); ok {
					if v, ok := s["resting_heart_rate_bpm"]; ok {
						days = append(days, map[string]any{"date": d["date"], "resting_heart_rate_bpm": v})
					}
				}
			}
			trendKey = "resting_heart_rate_bpm"
		}
	case "pai":
		col, err = h.c.EventsV1("PaiHealthInfo", "", from, to, 20)
		if err == nil {
			days, trendKey = zepp.PAI(col.Items, loc), "pai_7_day"
		}
	case "daily_goals":
		col, err = h.c.EventsV2("DailyHealth", "summary", from, to, 20)
		if err == nil {
			days = zepp.DailyHealth(col.Items)
		}
	case "body_charge":
		col, err = h.c.EventsV2("Charge", "real_data", from, to, 7)
		if err == nil {
			days, trendKey = zepp.BodyCharge(col.Items, loc), "avg"
		}
	default:
		return failure(fmt.Errorf("unknown metric %q", in.Metric))
	}
	if err != nil {
		return failure(err)
	}
	days = zepp.Within(days, from, to)
	sort.Slice(days, func(i, j int) bool { return fmt.Sprint(days[i]["date"]) < fmt.Sprint(days[j]["date"]) })
	out := map[string]any{"metric": in.Metric, "from_date": from, "to_date": to, "coverage": col.Coverage(), "days": days}
	if trendKey != "" {
		var vals []float64
		for _, d := range days {
			if f, ok := toF(d[trendKey]); ok {
				vals = append(vals, f)
			}
		}
		out["trend"] = trend(vals)
	}
	if len(days) == 0 {
		out["note"] = "No records returned. Not proof of absence: the watch may not record this metric, or it has not synced."
	}
	return result(out)
}

// trend compares the mean of the first and second halves of the period.
func trend(vals []float64) map[string]any {
	if len(vals) < 4 {
		return map[string]any{"samples": len(vals), "note": "too few points for a trend"}
	}
	half := len(vals) / 2
	mean := func(xs []float64) float64 {
		s := 0.0
		for _, x := range xs {
			s += x
		}
		return s / float64(len(xs))
	}
	a, b := mean(vals[:half]), mean(vals[half:])
	return map[string]any{"samples": len(vals), "first_half_avg": math.Round(a*10) / 10, "second_half_avg": math.Round(b*10) / 10,
		"change": math.Round((b-a)*10) / 10, "latest": vals[len(vals)-1]}
}

func (h *handler) periodSummary(ctx context.Context, _ *mcp.CallToolRequest, in Range) (*mcp.CallToolResult, any, error) {
	from, to, err := h.resolve(in, 7)
	if err != nil {
		return failure(err)
	}
	out := map[string]any{"from_date": from, "to_date": to}
	if col, err := h.c.BandDataRange(from, to); err != nil {
		return failure(err)
	} else {
		agg := map[string][]float64{}
		for _, row := range col.Items {
			d := zepp.SummariseDay(row)
			if f, ok := toF(d["steps"]); ok && f > 0 {
				agg["steps"] = append(agg["steps"], f)
			}
			if s, ok := d["sleep"].(map[string]any); ok {
				for _, k := range []string{"total_asleep_minutes", "deep_minutes", "rem_minutes", "sleep_score", "resting_heart_rate_bpm"} {
					if f, ok := toF(s[k]); ok && f > 0 {
						agg[k] = append(agg[k], f)
					}
				}
			}
		}
		activity := map[string]any{}
		for k, v := range agg {
			activity[k] = zepp.Stats(v)
		}
		out["daily"] = activity
		out["daily_coverage"] = col.Coverage()
	}
	if col, err := h.c.WorkoutHistory(from, to); err == nil {
		bySport := map[string]map[string]float64{}
		count := 0
		for _, row := range col.Items {
			w := zepp.NormaliseWorkout(row, h.c.Location)
			if d := fmt.Sprint(w["date"]); d < from || d > to {
				continue
			}
			count++
			sp := fmt.Sprint(w["sport"])
			t := bySport[sp]
			if t == nil {
				t = map[string]float64{}
				bySport[sp] = t
			}
			t["count"]++
			s, _ := w["summary"].(map[string]any)
			if f, ok := toF(s["moving_time_seconds"]); ok {
				t["minutes"] += f / 60
			}
			if f, ok := toF(s["distance_metres"]); ok {
				t["distance_km"] += f / 1000
			}
			if f, ok := toF(s["training_load"]); ok {
				t["training_load"] += f
			}
		}
		for _, t := range bySport {
			for k, v := range t {
				t[k] = math.Round(v*10) / 10
			}
		}
		out["workouts"] = map[string]any{"count": count, "by_sport": bySport, "coverage": col.Coverage()}
	}
	if col, err := h.c.EventsV2("readiness", "watch_score", from, to, 20); err == nil {
		var r, hrv []float64
		for _, d := range zepp.Within(zepp.Readiness(col.Items, h.c.Location), from, to) {
			if f, ok := toF(d["readiness_score"]); ok {
				r = append(r, f)
			}
			if f, ok := toF(d["overnight_hrv_rmssd_ms"]); ok {
				hrv = append(hrv, f)
			}
		}
		out["readiness"] = map[string]any{"readiness_score": zepp.Stats(r), "overnight_hrv_rmssd_ms": zepp.Stats(hrv)}
	}
	return result(out)
}

func (h *handler) profile(ctx context.Context, _ *mcp.CallToolRequest, _ noInput) (*mcp.CallToolResult, any, error) {
	out := map[string]any{}
	p, err := h.c.Profile()
	if err != nil {
		return failure(err)
	}
	if p.Status == "ok" {
		data, _ := p.Data.(map[string]any)
		if inner, ok := data["data"].(map[string]any); ok {
			data = inner
		}
		out["profile"] = zepp.ProfileSummary(data)
	} else {
		out["profile"] = p
	}
	if d, err := h.c.Devices(); err == nil && d.Status == "ok" {
		out["devices"] = zepp.DeviceSummary(d.Data)
	}
	out["note"] = "Identifying fields, pairing keys, MACs and serial numbers are never returned."
	return result(out)
}

func toF(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	}
	return 0, false
}

// Register adds every tool to the server.
func Register(s *mcp.Server, c *zepp.Client) {
	h := &handler{c: c}
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: ptr(true)}
	add := func(name, desc string) *mcp.Tool { return &mcp.Tool{Name: name, Description: desc, Annotations: ro} }

	mcp.AddTool(s, add("amaz_auth_status", "Check the Zepp login (logs in once if needed): token expiry, region, timezone. Use first if other tools fail."), h.authStatus)
	mcp.AddTool(s, add("amaz_period_summary", "One-call overview of a period: daily steps, sleep, resting HR, workouts by sport (count, minutes, km, training load), readiness and overnight HRV. Best start for weekly/monthly reviews."), h.periodSummary)
	mcp.AddTool(s, add("amaz_daily_summary", "Per-day steps, distance, calories, step goal, activity periods (walking/running minutes) and heart-rate stats; optional hourly steps."), h.dailySummary)
	mcp.AddTool(s, add("amaz_sleep", "Per-night sleep: light/deep/REM/awake minutes, total, score, resting HR, bed/wake times, latency, efficiency, naps; plus period averages."), h.sleep)
	mcp.AddTool(s, add("amaz_heart_rate", "Heart rate for one day from per-minute readings: min/max/avg, resting HR, and an averaged series (default 15-minute buckets)."), h.heartRate)
	mcp.AddTool(s, add("amaz_list_workouts", "Workouts recorded on the watch (all sports), newest first, with duration, distance, pace, HR, HR zones, training effect, training load, strength sets; plus totals by sport."), h.listWorkouts)
	mcp.AddTool(s, add("amaz_workout_detail", "One workout in depth: km splits, laps or strength sets, pauses, and downsampled HR/speed series. GPS is never returned."), h.workoutDetail)
	mcp.AddTool(s, add("amaz_health_metrics", "Daily series for one metric with a trend: readiness, hrv, resting_heart_rate, pai, daily_goals, body_charge."), h.healthMetric)
	mcp.AddTool(s, add("amaz_profile", "Height, weight, age, wear hand and paired devices (model, firmware, last sync). No identifying data."), h.profile)
}

func ptr[T any](v T) *T { return &v }
