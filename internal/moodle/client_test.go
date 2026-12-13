package moodle

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/pluginfile/f" {
			if r.URL.Query().Get("token") != "tok" {
				http.Error(w, "no", 403)
				return
			}
			io.WriteString(w, "data")
			return
		}
		r.ParseForm()
		if r.Form.Get("wstoken") != "tok" {
			io.WriteString(w, `{"exception":"moodle_exception","errorcode":"invalidtoken","message":"bad"}`)
			return
		}
		switch r.Form.Get("wsfunction") {
		case "core_webservice_get_site_info":
			io.WriteString(w, `{"userid":7}`)
		case "core_enrol_get_users_courses":
			if r.Form.Get("userid") != "7" {
				t.Errorf("userid = %q", r.Form.Get("userid"))
			}
			io.WriteString(w, `[{"id":3,"shortname":"M","fullname":"Math"}]`)
		case "core_course_get_contents":
			io.WriteString(w, `[{"name":"S","modules":[{"name":"m","modname":"resource","contents":[{"type":"file","filename":"a","filepath":"/","filesize":4,"fileurl":"x","timemodified":5}]}]}]`)
		}
	}))
	defer srv.Close()
	ctx := context.Background()

	c := NewClient(srv.URL+"/", "tok")
	uid, err := c.UserID(ctx)
	if err != nil || uid != 7 {
		t.Fatalf("UserID = %d, %v", uid, err)
	}
	cs, err := c.Courses(ctx, uid)
	if err != nil || len(cs) != 1 || cs[0].FullName != "Math" {
		t.Fatalf("Courses = %+v, %v", cs, err)
	}
	secs, err := c.Contents(ctx, 3)
	if err != nil || secs[0].Modules[0].Contents[0].FileSize != 4 {
		t.Fatalf("Contents = %+v, %v", secs, err)
	}
	body, err := c.Download(ctx, srv.URL+"/pluginfile/f?forcedownload=1")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(body)
	body.Close()
	if string(b) != "data" {
		t.Fatalf("download = %q", b)
	}

	bad := NewClient(srv.URL, "wrong")
	if _, err := bad.UserID(ctx); err == nil {
		t.Fatal("expected API error")
	} else if ae, ok := err.(*APIError); !ok || ae.Code != "invalidtoken" {
		t.Fatalf("err = %v", err)
	}
}
