package moodle

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const mobileService = "moodle_mobile_app"

// NormalizeSite turns user input such as "moodle.example.edu/" into a base URL.
func NormalizeSite(site string) string {
	site = strings.TrimSpace(site)
	if !strings.Contains(site, "://") {
		site = "https://" + site
	}
	return strings.TrimRight(site, "/")
}

// Login exchanges a username and password for a web service token.
func Login(ctx context.Context, baseURL, username, password string) (string, error) {
	v := url.Values{"username": {username}, "password": {password}, "service": {mobileService}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(baseURL, "/")+"/login/token.php", strings.NewReader(v.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := (&http.Client{Timeout: time.Minute}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("moodle: login: HTTP %s", resp.Status)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	var r struct {
		Token     string `json:"token"`
		Error     string `json:"error"`
		ErrorCode string `json:"errorcode"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return "", fmt.Errorf("moodle: login: unexpected response (is this a Moodle site?)")
	}
	if r.Token == "" {
		if r.Error == "" {
			r.Error = "no token returned"
		}
		return "", &APIError{Code: r.ErrorCode, Message: r.Error}
	}
	return r.Token, nil
}

// NewPassport returns a random value identifying one SSO login attempt.
func NewPassport() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// SSOURL is the page to open in a browser to log in through the site's own
// login flow (CAS, SAML, OAuth2, ...). Afterwards the browser is sent to a
// moodlemobile://token=... link that carries the token.
func SSOURL(baseURL, passport string) string {
	q := url.Values{"service": {mobileService}, "passport": {passport}, "urlscheme": {"moodlemobile"}}
	return strings.TrimRight(baseURL, "/") + "/admin/tool/mobile/launch.php?" + q.Encode()
}

// ParseSSOLink extracts the token from the moodlemobile://token=... link
// (or just its base64 part) obtained at the end of the SSO flow.
func ParseSSOLink(link string) (string, error) {
	s := strings.TrimSpace(link)
	if i := strings.Index(s, "token="); i >= 0 {
		s = s[i+len("token="):]
	}
	if u, err := url.QueryUnescape(s); err == nil {
		s = u
	}
	s = strings.TrimRight(s, "/= \t\r\n")
	raw, err := base64.RawStdEncoding.DecodeString(s)
	if err != nil {
		return "", errors.New("moodle: not a valid SSO link")
	}
	// Format: siteid:::token[:::privatetoken]
	parts := strings.Split(string(raw), ":::")
	if len(parts) < 2 || parts[1] == "" {
		return "", errors.New("moodle: SSO link contains no token")
	}
	return parts[1], nil
}
