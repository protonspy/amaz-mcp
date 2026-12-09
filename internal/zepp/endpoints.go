package zepp

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"time"
)

// Guards against walking an unbounded history in one tool call.
const (
	maxPages          = 40
	bandDataChunkDays = 31
)

// Collected is the result of a multi-request fetch, with an honest account of
// anything that did not come back.
type Collected struct {
	Status   string           `json:"status"` // ok | no_data | partial | error
	Items    []map[string]any `json:"-"`
	Requests int              `json:"requests"`
	Notes    []string         `json:"notes,omitempty"`
	Error    *Outcome         `json:"error,omitempty"`
}

func (c *Collected) Coverage() map[string]any {
	out := map[string]any{"status": c.Status, "requests": c.Requests, "items": len(c.Items)}
	if len(c.Notes) > 0 {
		out["notes"] = c.Notes
	}
	if c.Error != nil {
		out["error"] = c.Error
	}
	return out
}

func (c *Collected) finish(stoppedEarly bool) {
	switch {
	case c.Error != nil && len(c.Items) == 0:
		c.Status = "error"
	case c.Error != nil || stoppedEarly:
		c.Status = "partial"
	case len(c.Items) > 0:
		c.Status = "ok"
	default:
		c.Status = "no_data"
	}
}

const dateLayout = "2006-01-02"

// BandDataRange returns one band_data row per day (steps, sleep, per-minute
// heart rate and activity), fetched in 31-day chunks, oldest first.
func (c *Client) BandDataRange(from, to string) (*Collected, error) {
	uid, err := c.UserID()
	if err != nil {
		return nil, err
	}
	start, err := time.Parse(dateLayout, from)
	if err != nil {
		return nil, fmt.Errorf("from_date: %w", err)
	}
	last, err := time.Parse(dateLayout, to)
	if err != nil {
		return nil, fmt.Errorf("to_date: %w", err)
	}
	col := &Collected{}
	seen := map[string]bool{}
	day := start
	for !day.After(last) && col.Requests < maxPages {
		chunkEnd := day.AddDate(0, 0, bandDataChunkDays-1)
		if chunkEnd.After(last) {
			chunkEnd = last
		}
		out := c.Get("/v1/data/band_data.json", url.Values{
			"query_type":  {"detail"},
			"device_type": {"android_phone"},
			"userid":      {uid},
			"from_date":   {day.Format(dateLayout)},
			"to_date":     {chunkEnd.Format(dateLayout)},
		})
		col.Requests++
		switch out.Status {
		case "error":
			o := out
			col.Error = &o
			col.Notes = append(col.Notes, fmt.Sprintf("%s..%s failed (HTTP %d); those days are missing, not empty.",
				day.Format(dateLayout), chunkEnd.Format(dateLayout), out.HTTPStatus))
		case "ok":
			for _, row := range asMaps(getPath(out.Data, "data")) {
				d := str(row["date_time"])
				if !seen[d] {
					seen[d] = true
					col.Items = append(col.Items, row)
				}
			}
		}
		day = chunkEnd.AddDate(0, 0, 1)
	}
	sort.Slice(col.Items, func(i, j int) bool { return str(col.Items[i]["date_time"]) < str(col.Items[j]["date_time"]) })
	stopped := !day.After(last)
	if stopped {
		col.Notes = append(col.Notes, fmt.Sprintf("Stopped at %d requests; %s..%s not fetched.", maxPages, day.Format(dateLayout), to))
	}
	col.finish(stopped)
	return col, nil
}

// WorkoutHistory returns every workout (all sports) in the range. The "run"
// path segment is a fixed route name, not a filter.
func (c *Client) WorkoutHistory(from, to string) (*Collected, error) {
	uid, err := c.UserID()
	if err != nil {
		return nil, err
	}
	col := &Collected{}
	seen := map[string]bool{}
	cursor := ""
	stopped := false
	for {
		if col.Requests >= maxPages {
			col.Notes = append(col.Notes, fmt.Sprintf("Stopped after %d pages.", maxPages))
			stopped = true
			break
		}
		params := url.Values{"from_date": {from}, "to_date": {to}, "userid": {uid}}
		if cursor != "" {
			params.Set("trackid", cursor)
		}
		out := c.Get("/v1/sport/run/history.json", params)
		col.Requests++
		if out.Status == "error" {
			o := out
			col.Error = &o
			if len(col.Items) > 0 {
				col.Notes = append(col.Notes, fmt.Sprintf("A later page failed (HTTP %d); older workouts may be missing.", out.HTTPStatus))
			}
			break
		}
		if out.Status == "no_data" {
			break
		}
		added := 0
		for _, row := range parseWorkoutRows(out.Data) {
			k := str(row["trackid"])
			if !seen[k] {
				seen[k] = true
				col.Items = append(col.Items, row)
				added++
			}
		}
		next, ok := toFloat(getPath(out.Data, "data", "next"))
		if !ok || next <= 0 {
			break
		}
		if added == 0 {
			col.Notes = append(col.Notes, "Zepp reported more pages but repeated rows already seen; stopped.")
			stopped = true
			break
		}
		cursor = strconv.FormatInt(int64(next), 10)
	}
	col.finish(stopped)
	return col, nil
}

// Workout index rows arrive as a JSON string nested inside JSON.
func parseWorkoutRows(payload any) []map[string]any {
	rows := getPath(payload, "data", "summary")
	if rows == nil {
		rows = getPath(payload, "data")
	}
	if s, ok := rows.(string); ok {
		var v any
		if json.Unmarshal([]byte(s), &v) != nil {
			return nil
		}
		rows = v
	}
	return asMaps(rows)
}

func (c *Client) WorkoutDetail(trackID, source string) (Outcome, error) {
	uid, err := c.UserID()
	if err != nil {
		return Outcome{}, err
	}
	return c.Get("/v1/sport/run/detail.json", url.Values{"trackid": {trackID}, "source": {source}, "userid": {uid}}), nil
}

// dayBoundsMs pads the local-date range by a day each side: event families key
// items by UTC midnight while the user means local days. Callers filter back.
func (c *Client) dayBoundsMs(from, to string) (int64, int64, error) {
	s, err := time.ParseInLocation(dateLayout, from, c.Location)
	if err != nil {
		return 0, 0, err
	}
	e, err := time.ParseInLocation(dateLayout, to, c.Location)
	if err != nil {
		return 0, 0, err
	}
	return s.AddDate(0, 0, -1).UnixMilli(), e.AddDate(0, 0, 2).UnixMilli(), nil
}

// walkEvents pages an events route by moving "from" to the last timestamp seen
// (not past it: several items may share a timestamp), de-duplicating items.
func (c *Client) walkEvents(path string, base url.Values, fromMs, toMs int64, limit int) *Collected {
	col := &Collected{}
	seen := map[string]bool{}
	cursor := fromMs
	stopped := false
	for {
		if col.Requests >= maxPages {
			col.Notes = append(col.Notes, fmt.Sprintf("Stopped after %d pages; narrow the date range.", maxPages))
			stopped = true
			break
		}
		params := url.Values{}
		for k, v := range base {
			params[k] = v
		}
		params.Set("from", strconv.FormatInt(cursor, 10))
		params.Set("to", strconv.FormatInt(toMs, 10))
		params.Set("limit", strconv.Itoa(limit))
		out := c.Get(path, params)
		col.Requests++
		if out.Status == "error" {
			o := out
			col.Error = &o
			break
		}
		page := asMaps(getPath(out.Data, "items"))
		if len(page) == 0 {
			break
		}
		var lastTS int64 = -1
		for _, item := range page {
			b, _ := json.Marshal(item) // map keys are sorted: a stable identity
			if !seen[string(b)] {
				seen[string(b)] = true
				col.Items = append(col.Items, item)
			}
			if ts, ok := toFloat(item["timestamp"]); ok && int64(ts) > lastTS {
				lastTS = int64(ts)
			}
		}
		if len(page) < limit || lastTS < 0 {
			break
		}
		if lastTS > cursor {
			cursor = lastTS
		} else {
			col.Notes = append(col.Notes, fmt.Sprintf("More than %d records share one timestamp; extras were skipped.", limit))
			cursor = lastTS + 1
		}
	}
	col.finish(stopped)
	return col
}

// EventsV2 covers readiness, HRV, respiratory rate, Body Charge, DailyHealth.
func (c *Client) EventsV2(eventType, subType, from, to string, limit int) (*Collected, error) {
	if _, err := c.Credential(); err != nil {
		return nil, err
	}
	s, e, err := c.dayBoundsMs(from, to)
	if err != nil {
		return nil, err
	}
	return c.walkEvents("/v2/users/me/events", url.Values{"eventType": {eventType}, "subType": {subType}}, s, e, limit), nil
}

// EventsV1 covers all-day stress, PAI and SpO2 spot checks.
func (c *Client) EventsV1(eventType, subType, from, to string, limit int) (*Collected, error) {
	uid, err := c.UserID()
	if err != nil {
		return nil, err
	}
	s, e, err := c.dayBoundsMs(from, to)
	if err != nil {
		return nil, err
	}
	base := url.Values{"eventType": {eventType}, "reverse": {"false"}}
	if subType != "" {
		base.Set("subType", subType)
	}
	return c.walkEvents("/users/"+uid+"/events", base, s, e, limit), nil
}

func (c *Client) Profile() (Outcome, error) {
	if _, err := c.Credential(); err != nil {
		return Outcome{}, err
	}
	return c.Get("/huami.health.getUserInfo.json", nil), nil
}

// Devices returns raw device items. They carry the Bluetooth auth key, so
// callers must only read them through DeviceSummary's allowlist.
func (c *Client) Devices() (Outcome, error) {
	uid, err := c.UserID()
	if err != nil {
		return Outcome{}, err
	}
	return c.Get("/users/"+uid+"/devices", url.Values{"enableMultiDevice": {"true"}, "device_type": {"android_phone"}}), nil
}
