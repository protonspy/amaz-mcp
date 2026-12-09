package zepp

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Login protocol constants. They mirror the Zepp Android app's own login and
// were recovered by the community (huami-token, zepp-mcp). They are not
// secrets: they are fixed values inside every copy of the public app.
var (
	aesKey = []byte("xeNtBVqzDc6tuNTh")
	aesIV  = []byte("MAAAYAAAAAAAAABg")
)

const (
	authHost        = "api-user.zepp.com"
	defaultDataHost = "api-mifit.zepp.com"
	redirectURI     = "https://s3-us-west-2.amazonaws.com/hm-registration/successsignin.html"

	// Step 2 registers the token under the retired Mi Fit client id instead of
	// the real Zepp app id (com.huami.midong). Huami keys sessions by
	// (user, app_name): logging in as the Zepp app would sign the phone out.
	clientAppName = "com.xiaomi.hm.health"

	appVersion = "9.12.5"
	appBuild   = "151689"

	// Do not attempt another password login for this long after Zepp rejected
	// the credentials. Zepp counts failures against a shared 10-attempt lockout.
	loginFailureCooldown = 6 * time.Hour
)

var step1Headers = map[string]string{
	"app_name":     "com.huami.midong",
	"appname":      "com.huami.midong",
	"cv":           appBuild + "_" + appVersion,
	"v":            "2.0",
	"appplatform":  "android_phone",
	"vb":           "202509151347",
	"vn":           appVersion,
	"x-hm-ekv":     "1",
	"user-agent":   "Zepp/" + appVersion + " (Pixel 4; Android 12; Density/2.75)",
	"content-type": "application/x-www-form-urlencoded; charset=UTF-8",
}

var step2Headers = map[string]string{
	"app_name":     "com.huami.webapp",
	"appname":      "com.huami.webapp",
	"origin":       "https://user.zepp.com",
	"referer":      "https://user.zepp.com/",
	"content-type": "application/x-www-form-urlencoded; charset=UTF-8",
	"user-agent":   "Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0",
}

// LoginError is safe to show to the model: it never contains secrets.
type LoginError struct{ Msg string }

func (e *LoginError) Error() string { return e.Msg }

// Credential is the long-lived API token returned by the login.
type Credential struct {
	AppToken    string  `json:"app_token"`
	UserID      string  `json:"user_id"`
	RegionHost  string  `json:"region_host"`
	CountryCode string  `json:"country_code"`
	ExpiresAt   float64 `json:"expires_at"`
}

// Expired reports true an hour before the real expiry, so a token never runs
// out in the middle of a multi-page fetch.
func (c *Credential) Expired() bool {
	return float64(time.Now().Unix()) >= c.ExpiresAt-3600
}

func (c *Credential) ExpiryTime() time.Time {
	return time.Unix(int64(c.ExpiresAt), 0).UTC()
}

func pkcs7Pad(b []byte, size int) []byte {
	n := size - len(b)%size
	return append(b, bytes.Repeat([]byte{byte(n)}, n)...)
}

func encryptPayload(body []byte) ([]byte, error) {
	block, err := aes.NewCipher(aesKey)
	if err != nil {
		return nil, err
	}
	padded := pkcs7Pad(body, aes.BlockSize)
	out := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, aesIV).CryptBlocks(out, padded)
	return out, nil
}

// Login performs the two-step password login. Exactly one attempt per step:
// it never retries, because every failure counts toward an account lockout.
func Login(hc *http.Client, email, password, country string, cache *Cache) (*Credential, error) {
	if err := cache.checkLoginCooldown(); err != nil {
		return nil, err
	}

	form := url.Values{}
	form.Set("emailOrPhone", email)
	form.Set("password", password)
	form.Set("state", "REDIRECTION")
	form.Set("client_id", "HuaMi")
	form.Set("redirect_uri", redirectURI)
	form.Set("region", "us-west-2")
	form.Add("token", "access")
	form.Add("token", "refresh")
	form.Set("country_code", country)

	payload, err := encryptPayload([]byte(form.Encode()))
	if err != nil {
		return nil, err
	}

	req, _ := http.NewRequest(http.MethodPost, "https://"+authHost+"/v2/registrations/tokens", bytes.NewReader(payload))
	for k, v := range step1Headers {
		req.Header.Set(k, v)
	}
	noRedirect := *hc
	noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := noRedirect.Do(req)
	if err != nil {
		return nil, &LoginError{Msg: "network error contacting Zepp login: " + err.Error()}
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()

	loc, _ := url.Parse(resp.Header.Get("Location"))
	var q url.Values
	if loc != nil {
		q = loc.Query()
	}
	access := q.Get("access")
	if access == "" {
		reason := q.Get("error")
		if reason == "" {
			reason = fmt.Sprintf("no access code returned (HTTP %d)", resp.StatusCode)
		}
		detail := ""
		if a := q.Get("attempts"); a != "" {
			detail = fmt.Sprintf(" (failed attempt %s of %s)", a, q.Get("max_attempts"))
		}
		cache.recordLoginFailure(reason + detail)
		return nil, &LoginError{Msg: fmt.Sprintf(
			"Zepp rejected the login: %s%s. Check ZEPP_EMAIL/ZEPP_PASSWORD (the account must use "+
				"email+password, not Apple/Google sign-in). Logins are now blocked for %s to avoid "+
				"an account lockout; delete %s to allow a new attempt sooner.",
			reason, detail, loginFailureCooldown, cache.failurePath())}
	}

	form2 := url.Values{}
	form2.Set("code", access)
	form2.Set("device_id", cache.DeviceID())
	form2.Set("grant_type", "access_token")
	form2.Set("third_name", "huami")
	form2.Set("app_name", clientAppName)
	form2.Set("country_code", country)
	form2.Set("device_model", "android_phone")
	form2.Set("app_version", appVersion)
	form2.Set("allow_registration", "false")
	form2.Set("lang", "en")
	form2.Set("dn", "api-mifit.zepp.com,api-user.zepp.com,api-watch.zepp.com,auth.zepp.com")
	form2.Set("source", "com.huami.watch.hmwatchmanager:"+appVersion+":"+appBuild)

	req2, _ := http.NewRequest(http.MethodPost, "https://"+defaultDataHost+"/v2/client/login", strings.NewReader(form2.Encode()))
	for k, v := range step2Headers {
		req2.Header.Set(k, v)
	}
	resp2, err := hc.Do(req2)
	if err != nil {
		return nil, &LoginError{Msg: "network error during Zepp token exchange: " + err.Error()}
	}
	defer resp2.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp2.Body, 1<<20))

	var parsed struct {
		Result    any `json:"result"`
		TokenInfo struct {
			AppToken string `json:"app_token"`
			AppTTL   any    `json:"app_ttl"`
			UserID   any    `json:"user_id"`
		} `json:"token_info"`
		RegistInfo struct {
			CountryCode string `json:"country_code"`
		} `json:"regist_info"`
		Domains []struct {
			Host   string   `json:"host"`
			Cnames []string `json:"cnames"`
		} `json:"domains"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, &LoginError{Msg: fmt.Sprintf("token exchange returned HTTP %d with a non-JSON body", resp2.StatusCode)}
	}
	if parsed.TokenInfo.AppToken == "" {
		return nil, &LoginError{Msg: fmt.Sprintf("token exchange returned HTTP %d but no app_token (result=%v)", resp2.StatusCode, parsed.Result)}
	}

	ttl := 2592000.0 // observed: 30 days
	if v, ok := toFloat(parsed.TokenInfo.AppTTL); ok && v > 0 {
		ttl = v
	}
	host := defaultDataHost
	for _, d := range parsed.Domains {
		if d.Host == defaultDataHost && len(d.Cnames) > 0 && d.Cnames[0] != "" {
			host = d.Cnames[0]
			break
		}
	}
	cc := parsed.RegistInfo.CountryCode
	if cc == "" {
		cc = country
	}
	cache.clearLoginFailure()
	return &Credential{
		AppToken:    parsed.TokenInfo.AppToken,
		UserID:      fmt.Sprint(parsed.TokenInfo.UserID),
		RegionHost:  host,
		CountryCode: cc,
		ExpiresAt:   float64(time.Now().Unix()) + ttl,
	}, nil
}

// Cache holds the token, a stable device id and the login-failure latch.
// Only credentials live here; health data is never written to disk.
type Cache struct {
	Dir      string
	Disabled bool
}

func NewCacheFromEnv() *Cache {
	v := strings.TrimSpace(os.Getenv("ZEPP_TOKEN_CACHE"))
	switch strings.ToLower(v) {
	case "0", "off", "none":
		home, _ := os.UserHomeDir()
		return &Cache{Dir: filepath.Join(home, ".amaz-mcp"), Disabled: true}
	case "":
		home, _ := os.UserHomeDir()
		return &Cache{Dir: filepath.Join(home, ".amaz-mcp")}
	default:
		return &Cache{Dir: expandHome(v)}
	}
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, p[2:])
	}
	return p
}

func (c *Cache) tokenPath() string   { return filepath.Join(c.Dir, "token.json") }
func (c *Cache) devicePath() string  { return filepath.Join(c.Dir, "device_id") }
func (c *Cache) failurePath() string { return filepath.Join(c.Dir, "login_failed") }

func (c *Cache) write(path string, data []byte) {
	if err := os.MkdirAll(c.Dir, 0o700); err != nil {
		return
	}
	_ = os.WriteFile(path, data, 0o600)
}

func (c *Cache) Load() *Credential {
	if c.Disabled {
		return nil
	}
	b, err := os.ReadFile(c.tokenPath())
	if err != nil {
		return nil
	}
	var cred Credential
	if json.Unmarshal(b, &cred) != nil || cred.AppToken == "" || cred.Expired() {
		return nil
	}
	return &cred
}

func (c *Cache) Save(cred *Credential) {
	if c.Disabled {
		return
	}
	b, _ := json.MarshalIndent(cred, "", "  ")
	c.write(c.tokenPath(), b)
}

func (c *Cache) Clear() { _ = os.Remove(c.tokenPath()) }

// DeviceID is stable across logins so a re-login does not look like a new
// device registering on the account.
func (c *Cache) DeviceID() string {
	if !c.Disabled {
		if b, err := os.ReadFile(c.devicePath()); err == nil {
			if s := strings.TrimSpace(string(b)); s != "" {
				return s
			}
		}
	}
	id := newUUID()
	if !c.Disabled {
		c.write(c.devicePath(), []byte(id))
	}
	return id
}

// The failure latch is always on disk (even with the token cache disabled):
// an MCP client may restart the server per conversation, and an in-memory
// latch would let each restart burn another login attempt.
func (c *Cache) recordLoginFailure(reason string) {
	c.write(c.failurePath(), []byte(strconv.FormatInt(time.Now().Unix(), 10)+"\n"+reason+"\n"))
}

func (c *Cache) clearLoginFailure() { _ = os.Remove(c.failurePath()) }

func (c *Cache) checkLoginCooldown() error {
	b, err := os.ReadFile(c.failurePath())
	if err != nil {
		return nil
	}
	first, rest, _ := strings.Cut(string(b), "\n")
	ts, err := strconv.ParseInt(strings.TrimSpace(first), 10, 64)
	if err != nil {
		return nil
	}
	until := time.Unix(ts, 0).Add(loginFailureCooldown)
	if time.Now().After(until) {
		return nil
	}
	return &LoginError{Msg: fmt.Sprintf(
		"login blocked until %s: the last attempt was rejected (%s). This protects the account "+
			"from Zepp's 10-attempt lockout. Fix the credentials, then delete %s to retry.",
		until.Format(time.RFC3339), strings.TrimSpace(rest), c.failurePath())}
}

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

var errNoCredentials = errors.New("ZEPP_EMAIL and ZEPP_PASSWORD are not set (use --env-file or the environment)")
