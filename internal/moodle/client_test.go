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
		case "mod_forum_get_forum_discussions":
			io.WriteString(w, `{"discussions":[{"discussion":4,"subject":"S","message":"m","userfullname":"A","created":1}]}`)
		case "gradereport_user_get_grade_items":
			io.WriteString(w, `{"usergrades":[{"gradeitems":[{"itemname":"HW","gradeformatted":"9"}]}]}`)
		case "core_message_get_conversation_messages":
			io.WriteString(w, `{"members":[{"id":2,"fullname":"Bob"}],"messages":[{"id":1,"useridfrom":2,"text":"hi","timecreated":3}]}`)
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
	ds, err := c.ForumDiscussions(ctx, 1)
	if err != nil || len(ds) != 1 || ds[0].Discussion != 4 || ds[0].Author != "A" {
		t.Fatalf("ForumDiscussions = %+v, %v", ds, err)
	}
	gi, err := c.GradeItems(ctx, 3, uid)
	if err != nil || len(gi) != 1 || gi[0].Grade != "9" {
		t.Fatalf("GradeItems = %+v, %v", gi, err)
	}
	mem, msgs, err := c.ConversationMessages(ctx, uid, 1)
	if err != nil || len(mem) != 1 || len(msgs) != 1 || msgs[0].UserFrom != 2 {
		t.Fatalf("ConversationMessages = %+v %+v, %v", mem, msgs, err)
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
