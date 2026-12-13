// Package moodle is a minimal client for Moodle's REST web service API.
package moodle

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client talks to a Moodle site using a web service token.
type Client struct {
	BaseURL string // e.g. https://moodle.example.edu
	Token   string
	HTTP    *http.Client
}

func NewClient(baseURL, token string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Token:   token,
		HTTP:    &http.Client{Timeout: 5 * time.Minute},
	}
}

type Course struct {
	ID        int64  `json:"id"`
	ShortName string `json:"shortname"`
	FullName  string `json:"fullname"`
}

type Content struct {
	Type         string `json:"type"` // "file", "url", ...
	FileName     string `json:"filename"`
	FilePath     string `json:"filepath"`
	FileSize     int64  `json:"filesize"`
	FileURL      string `json:"fileurl"`
	TimeModified int64  `json:"timemodified"`
}

type Module struct {
	ID       int64     `json:"id"`
	Name     string    `json:"name"`
	ModName  string    `json:"modname"`
	Contents []Content `json:"contents"`
}

type Section struct {
	ID      int64    `json:"id"`
	Name    string   `json:"name"`
	Section int      `json:"section"`
	Modules []Module `json:"modules"`
}

// APIError is an exception reported by Moodle.
type APIError struct {
	Code    string
	Message string
}

func (e *APIError) Error() string { return fmt.Sprintf("moodle: %s: %s", e.Code, e.Message) }

func (c *Client) call(ctx context.Context, fn string, params url.Values, out any) error {
	v := url.Values{}
	for k, vs := range params {
		v[k] = vs
	}
	v.Set("wstoken", c.Token)
	v.Set("wsfunction", fn)
	v.Set("moodlewsrestformat", "json")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.BaseURL+"/webservice/rest/server.php", strings.NewReader(v.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("moodle: %s: HTTP %s", fn, resp.Status)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	var apiErr struct {
		Exception string `json:"exception"`
		ErrorCode string `json:"errorcode"`
		Message   string `json:"message"`
	}
	// Errors come back as a JSON object; successes may be an array.
	if json.Unmarshal(body, &apiErr) == nil && apiErr.Exception != "" {
		return &APIError{Code: apiErr.ErrorCode, Message: apiErr.Message}
	}
	return json.Unmarshal(body, out)
}

// UserID returns the id of the user owning the token.
func (c *Client) UserID(ctx context.Context) (int64, error) {
	var info struct {
		UserID int64 `json:"userid"`
	}
	if err := c.call(ctx, "core_webservice_get_site_info", nil, &info); err != nil {
		return 0, err
	}
	return info.UserID, nil
}

// Courses lists the courses the user is enrolled in.
func (c *Client) Courses(ctx context.Context, userID int64) ([]Course, error) {
	var out []Course
	err := c.call(ctx, "core_enrol_get_users_courses",
		url.Values{"userid": {fmt.Sprint(userID)}}, &out)
	return out, err
}

// Contents returns the sections, modules and files of a course.
func (c *Client) Contents(ctx context.Context, courseID int64) ([]Section, error) {
	var out []Section
	err := c.call(ctx, "core_course_get_contents",
		url.Values{"courseid": {fmt.Sprint(courseID)}}, &out)
	return out, err
}

// Download opens a file URL as returned in Content.FileURL, adding the token.
// The caller must close the returned body.
func (c *Client) Download(ctx context.Context, fileURL string) (io.ReadCloser, error) {
	u, err := url.Parse(fileURL)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("token", c.Token)
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("moodle: download: HTTP %s", resp.Status)
	}
	return resp.Body, nil
}
