package zepp

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Outcome is a response plus an explicit verdict. An empty HTTP 200 is
// reported as "no_data", never as proof that nothing happened: Zepp returns
// the same empty 200 for a quiet day and for a request it silently rejected.
type Outcome struct {
	Status     string `json:"status"` // ok | no_data | error
	HTTPStatus int    `json:"http_status"`
	ErrorKind  string `json:"error_kind,omitempty"`
	Note       string `json:"note,omitempty"`
	Data       any    `json:"data,omitempty"`
}

const noDataNote = "Zepp returned HTTP 200 with an empty payload: either there is no data for " +
	"this range, or the request was rejected in a way the API does not report. Do not present " +
	"it as confirmed absence."

var errorKinds = map[int][2]string{
	400: {"bad_request", "Zepp rejected the parameters."},
	401: {"unauthorized", "The app token was rejected."},
	403: {"forbidden", "The account may not read this route."},
	404: {"not_found", "No such route: the path is wrong, which says nothing about the data."},
	429: {"rate_limited", "Zepp is rate limiting this client; wait before asking again."},
}

type cacheEntry struct {
	expires time.Time
	out     Outcome
}

// Client talks to the Zepp mobile API on behalf of one account.
type Client struct {
	email, password, country string
	Location                 *time.Location

	hc    *http.Client
	cache *Cache

	mu   sync.Mutex
	cred *Credential

	paceMu      sync.Mutex
	nextSlot    time.Time
	minInterval time.Duration

	respMu     sync.Mutex
	resp       map[string]cacheEntry
	respOn     bool
	Requests   int
	reqCounter sync.Mutex
}

// NewClientFromEnv reads ZEPP_* settings from the environment.
func NewClientFromEnv() (*Client, error) {
	email := strings.TrimSpace(os.Getenv("ZEPP_EMAIL"))
	password := os.Getenv("ZEPP_PASSWORD")
	country := strings.TrimSpace(os.Getenv("ZEPP_COUNTRY"))
	if country == "" {
		country = "US"
	}
	loc := time.Local
	if tz := strings.TrimSpace(os.Getenv("ZEPP_TIMEZONE")); tz != "" {
		l, err := time.LoadLocation(tz)
		if err != nil {
			return nil, fmt.Errorf("ZEPP_TIMEZONE %q: %w", tz, err)
		}
		loc = l
	}
	interval := 350 * time.Millisecond
	if v := os.Getenv("ZEPP_MIN_REQUEST_INTERVAL"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f >= 0 {
			interval = time.Duration(f * float64(time.Second))
		}
	}
	respOn := true
	switch strings.ToLower(os.Getenv("ZEPP_RESPONSE_CACHE")) {
	case "0", "off", "none":
		respOn = false
	}
	return &Client{
		email: email, password: password, country: country, Location: loc,
		hc:          &http.Client{Timeout: 30 * time.Second},
		cache:       NewCacheFromEnv(),
		minInterval: interval,
		resp:        map[string]cacheEntry{},
		respOn:      respOn,
	}, nil
}

// Credential returns a valid token: in memory, then disk cache, then login.
func (c *Client) Credential() (*Credential, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cred != nil && !c.cred.Expired() {
		return c.cred, nil
	}
	if cached := c.cache.Load(); cached != nil {
		c.cred = cached
		return cached, nil
	}
	if c.email == "" || c.password == "" {
		return nil, &LoginError{Msg: errNoCredentials.Error()}
	}
	cred, err := Login(c.hc, c.email, c.password, c.country, c.cache)
	if err != nil {
		return nil, err
	}
	c.cache.Save(cred)
	c.cred = cred
	return cred, nil
}

// CachedCredential reports the current token without triggering a login.
func (c *Client) CachedCredential() *Credential {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cred != nil {
		return c.cred
	}
	return c.cache.Load()
}

func (c *Client) reauthenticate() (*Credential, error) {
	c.mu.Lock()
	c.cache.Clear()
	c.cred = nil
	c.mu.Unlock()
	return c.Credential()
}

func (c *Client) UserID() (string, error) {
	cred, err := c.Credential()
	if err != nil {
		return "", err
	}
	return cred.UserID, nil
}

func cacheKey(path string, params url.Values) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(path)
	for _, k := range keys {
		b.WriteString("|" + k + "=" + strings.Join(params[k], ","))
	}
	return b.String()
}

// Ranges reaching into the last week can still change (late watch syncs), so
// they expire in five minutes; older ranges in an hour.
func (c *Client) cacheTTL(params url.Values, status string) time.Duration {
	if status != "ok" {
		return 5 * time.Minute
	}
	end := ""
	for _, k := range []string{"to_date", "to"} {
		if v := params.Get(k); v != "" {
			end = v
			break
		}
	}
	if end == "" {
		return 5 * time.Minute
	}
	var day time.Time
	if n, err := strconv.ParseInt(end, 10, 64); err == nil && len(end) >= 12 {
		day = time.UnixMilli(n)
	} else if t, err := time.Parse("2006-01-02", end[:min(10, len(end))]); err == nil {
		day = t
	} else {
		return 5 * time.Minute
	}
	if day.After(time.Now().AddDate(0, 0, -7)) {
		return 5 * time.Minute
	}
	return time.Hour
}

// Get performs one GET against the account's regional data host.
func (c *Client) Get(path string, params url.Values) Outcome {
	if params == nil {
		params = url.Values{}
	}
	key := cacheKey(path, params)
	if c.respOn {
		c.respMu.Lock()
		if e, ok := c.resp[key]; ok && time.Now().Before(e.expires) {
			c.respMu.Unlock()
			return e.out
		}
		c.respMu.Unlock()
	}

	cred, err := c.Credential()
	if err != nil {
		return Outcome{Status: "error", HTTPStatus: 401, ErrorKind: "login", Note: err.Error()}
	}
	out := c.request(cred, path, params)
	if out.HTTPStatus == 401 {
		cred, err = c.reauthenticate()
		if err != nil {
			return Outcome{Status: "error", HTTPStatus: 401, ErrorKind: "unauthorized", Note: err.Error()}
		}
		out = c.request(cred, path, params)
	}
	if c.respOn && (out.Status == "ok" || out.Status == "no_data") {
		c.respMu.Lock()
		if len(c.resp) > 256 {
			c.resp = map[string]cacheEntry{}
		}
		c.resp[key] = cacheEntry{expires: time.Now().Add(c.cacheTTL(params, out.Status)), out: out}
		c.respMu.Unlock()
	}
	return out
}

func (c *Client) pace() {
	if c.minInterval <= 0 {
		return
	}
	c.paceMu.Lock()
	now := time.Now()
	slot := now
	if c.nextSlot.After(now) {
		slot = c.nextSlot
	}
	c.nextSlot = slot.Add(c.minInterval)
	c.paceMu.Unlock()
	if d := time.Until(slot); d > 0 {
		time.Sleep(d)
	}
}

func (c *Client) request(cred *Credential, path string, params url.Values) Outcome {
	c.pace()
	c.reqCounter.Lock()
	c.Requests++
	c.reqCounter.Unlock()

	u := "https://" + cred.RegionHost + path
	if len(params) > 0 {
		u += "?" + params.Encode()
	}
	req, _ := http.NewRequest(http.MethodGet, u, nil)
	req.Header.Set("apptoken", cred.AppToken)
	resp, err := c.hc.Do(req)
	if err != nil {
		return Outcome{Status: "error", ErrorKind: "network", Note: "network error: " + scrub(err.Error(), cred)}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))

	shown := strings.ReplaceAll(path, cred.UserID, "{uid}")
	if resp.StatusCode >= 400 {
		kind, meaning := "http_error", "Unexpected HTTP status."
		if k, ok := errorKinds[resp.StatusCode]; ok {
			kind, meaning = k[0], k[1]
		} else if resp.StatusCode >= 500 {
			kind, meaning = "server_error", "Zepp failed server-side."
		}
		snippet := string(body)
		if len(snippet) > 200 {
			snippet = snippet[:200]
		}
		return Outcome{Status: "error", HTTPStatus: resp.StatusCode, ErrorKind: kind,
			Note: fmt.Sprintf("Zepp returned HTTP %d for %s. %s Body starts: %q", resp.StatusCode, shown, meaning, scrub(snippet, cred))}
	}
	var payload any
	if err := json.Unmarshal(body, &payload); err != nil {
		return Outcome{Status: "error", HTTPStatus: resp.StatusCode, Note: "response was not JSON"}
	}
	if isEmpty(payload) {
		return Outcome{Status: "no_data", HTTPStatus: resp.StatusCode, Data: payload, Note: noDataNote}
	}
	return Outcome{Status: "ok", HTTPStatus: resp.StatusCode, Data: payload}
}

func scrub(s string, cred *Credential) string {
	if cred.UserID != "" {
		s = strings.ReplaceAll(s, cred.UserID, "{uid}")
	}
	if cred.AppToken != "" {
		s = strings.ReplaceAll(s, cred.AppToken, "{token}")
	}
	return s
}

// v1 routes wrap results in "data", v2 events in "items".
func isEmpty(payload any) bool {
	switch p := payload.(type) {
	case nil:
		return true
	case []any:
		return len(p) == 0
	case map[string]any:
		if len(p) == 0 {
			return true
		}
		if items, ok := p["items"]; ok {
			return emptyValue(items)
		}
		if inner, ok := p["data"]; ok {
			if emptyValue(inner) {
				return true
			}
			if m, ok := inner.(map[string]any); ok {
				for k, v := range m {
					if k != "next" && !emptyValue(v) {
						return false
					}
				}
				return true
			}
		}
		return false
	}
	return false
}

func emptyValue(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	case []any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	}
	return false
}
