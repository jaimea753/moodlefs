package moodle

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseSSOLink(t *testing.T) {
	b := base64.StdEncoding.EncodeToString([]byte("site123:::tok:::priv"))
	for _, in := range []string{"moodlemobile://token=" + b, "moodlemobile://token=" + b + "/", b} {
		if got, err := ParseSSOLink(in); err != nil || got != "tok" {
			t.Errorf("ParseSSOLink(%q) = %q, %v", in, got, err)
		}
	}
	if _, err := ParseSSOLink("junk!"); err == nil {
		t.Error("expected error")
	}
}

func TestLogin(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("password") == "pw" {
			io.WriteString(w, `{"token":"abc"}`)
			return
		}
		io.WriteString(w, `{"error":"Invalid login","errorcode":"invalidlogin"}`)
	}))
	defer srv.Close()
	if tok, err := Login(context.Background(), srv.URL, "u", "pw"); err != nil || tok != "abc" {
		t.Fatalf("Login = %q, %v", tok, err)
	}
	if _, err := Login(context.Background(), srv.URL, "u", "bad"); err == nil {
		t.Fatal("expected error")
	}
	if got := NormalizeSite(" moodle.example.edu/ "); got != "https://moodle.example.edu" {
		t.Fatalf("NormalizeSite = %q", got)
	}
}
