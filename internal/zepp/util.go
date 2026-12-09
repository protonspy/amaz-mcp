package zepp

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// getPath walks nested maps: getPath(v, "data", "next").
func getPath(v any, keys ...string) any {
	cur := v
	for _, k := range keys {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[k]
	}
	return cur
}

func asMap(v any) map[string]any {
	if s, ok := v.(string); ok && strings.HasPrefix(strings.TrimSpace(s), "{") {
		var m map[string]any
		if json.Unmarshal([]byte(s), &m) == nil {
			return m
		}
	}
	m, _ := v.(map[string]any)
	return m
}

func asMaps(v any) []map[string]any {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1e15 {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return fmt.Sprint(x)
	}
}

// toFloat accepts numbers and numeric strings: Zepp sends "756.0" about half
// the time.
func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	}
	return 0, false
}

func round(f float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(f*p) / p
}

// num renders whole numbers as ints so the JSON reads naturally.
func num(f float64) any {
	if f == math.Trunc(f) && math.Abs(f) < 1e15 {
		return int64(f)
	}
	return f
}

// Sentinels: Zepp uses a different not-applicable marker per field family,
// and several look like plausible readings (-20000 m altitude, 0% SpO2).
var sentinels = map[string][]float64{
	"altitude":    {-20000, -1},
	"angle":       {-361},
	"elevation":   {-100, -1},
	"temperature": {-274, -273, -1},
	"percentage":  {0, -1},
	"frequency":   {0, -1, -60},
	"pace":        {0, -1},
	"ratio":       {0, -1},
	"count":       {0, -1},
	"rtpc":        {21, -1},
	"default":     {-1},
}

func clean(v any, family string) (float64, bool) {
	f, ok := toFloat(v)
	if !ok {
		return 0, false
	}
	list, ok := sentinels[family]
	if !ok {
		list = sentinels["default"]
	}
	for _, s := range list {
		if f == s {
			return 0, false
		}
	}
	return f, true
}

func formatPace(seconds float64, unit string) string {
	w := int(seconds)
	return fmt.Sprintf("%d:%02d/%s", w/60, w%60, unit)
}

// zoneFor resolves an IANA name from a payload, falling back to the client's.
func zoneFor(name any, fallback *time.Location) *time.Location {
	if s, ok := name.(string); ok && s != "" {
		if l, err := time.LoadLocation(s); err == nil {
			return l
		}
	}
	return fallback
}

func isoMs(ms float64, loc *time.Location) string {
	return time.UnixMilli(int64(ms)).In(loc).Format("2006-01-02T15:04:05-07:00")
}

func localDate(ms float64, loc *time.Location) string {
	return time.UnixMilli(int64(ms)).In(loc).Format(dateLayout)
}

// Within keeps records whose "date" lies in [from, to].
func Within(records []map[string]any, from, to string) []map[string]any {
	out := make([]map[string]any, 0, len(records))
	for _, r := range records {
		d := str(r["date"])
		if d >= from && d <= to {
			out = append(out, r)
		}
	}
	return out
}

// Stats summarises a series of numbers.
func Stats(values []float64) map[string]any {
	if len(values) == 0 {
		return nil
	}
	lo, hi, sum := values[0], values[0], 0.0
	for _, v := range values {
		lo = math.Min(lo, v)
		hi = math.Max(hi, v)
		sum += v
	}
	return map[string]any{"count": len(values), "min": num(lo), "max": num(hi), "avg": round(sum/float64(len(values)), 1)}
}
