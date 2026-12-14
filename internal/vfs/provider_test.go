package vfs

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"moodlefs/internal/moodle"
)

type fakeSrc struct{ contentsCalls, downloads, posts int }

func (f *fakeSrc) UserID(context.Context) (int64, error) { return 1, nil }
func (f *fakeSrc) Courses(context.Context, int64) ([]moodle.Course, error) {
	return []moodle.Course{{ID: 9, FullName: "Math"}}, nil
}
func (f *fakeSrc) Contents(context.Context, int64) ([]moodle.Section, error) {
	f.contentsCalls++
	return []moodle.Section{{Name: "S", Modules: []moodle.Module{{Name: "m", ModName: "resource",
		Contents: []moodle.Content{{Type: "file", FileName: "a.txt", FilePath: "/", FileSize: 5, FileURL: "u", TimeModified: 1}}}}}}, nil
}
func (f *fakeSrc) Download(context.Context, string) (io.ReadCloser, error) {
	f.downloads++
	return io.NopCloser(strings.NewReader("hello")), nil
}

func (f *fakeSrc) Forums(context.Context, int64) ([]moodle.Forum, error) {
	return []moodle.Forum{{ID: 1, Type: "news", Name: "News"}, {ID: 2, Type: "general", Name: "Chat"}}, nil
}
func (f *fakeSrc) ForumDiscussions(_ context.Context, id int64) ([]moodle.Discussion, error) {
	return []moodle.Discussion{{Discussion: 40 + id, Subject: "Hi", Message: "<p>Body</p>", Author: "Ann", Created: 86400}}, nil
}
func (f *fakeSrc) DiscussionPosts(context.Context, int64) ([]moodle.Post, error) {
	f.posts++
	return []moodle.Post{{ID: 1, Subject: "Hi", Message: "<p>Body</p>", TimeCreated: 1}}, nil
}
func (f *fakeSrc) GradeItems(context.Context, int64, int64) ([]moodle.GradeItem, error) {
	return []moodle.GradeItem{{ItemName: "HW1", Grade: "9", Range: "0-10"}}, nil
}
func (f *fakeSrc) Conversations(context.Context, int64) ([]moodle.Conversation, error) {
	return []moodle.Conversation{{ID: 5, Name: "Bob"}}, nil
}
func (f *fakeSrc) ConversationMessages(context.Context, int64, int64) ([]moodle.Member, []moodle.Message, error) {
	return []moodle.Member{{ID: 1, FullName: "Me"}, {ID: 2, FullName: "Bob"}},
		[]moodle.Message{{ID: 1, UserFrom: 2, Text: "yo", TimeCreated: 5}}, nil
}

func TestProviderExtras(t *testing.T) {
	src := &fakeSrc{}
	p := NewProvider(src, time.Minute, t.TempDir())
	ctx := context.Background()
	root, err := p.Course(ctx, 9)
	if err != nil {
		t.Fatal(err)
	}
	ann := root.Resolve([]string{"_announcements", "1970-01-02 Hi.md"})
	if ann == nil || !strings.Contains(string(ann.Data), "Body") || ann.Size == 0 {
		t.Fatalf("announcement = %+v", ann)
	}
	if g := root.Resolve([]string{"_grades.md"}); g == nil || !strings.Contains(string(g.Data), "| HW1 | 9 | 0-10 | - |") {
		t.Fatalf("grades = %+v", g)
	}
	th := root.Resolve([]string{"_forums", "Chat", "1970-01-02 Hi.md"})
	if th == nil || !th.Generated() || p.Size(th) != 0 {
		t.Fatalf("thread = %+v", th)
	}
	for range 2 {
		data, err := p.Generated(ctx, th)
		if err != nil || !strings.Contains(string(data), "# Hi") {
			t.Fatalf("thread data = %q, %v", data, err)
		}
	}
	if src.posts != 1 || p.Size(th) == 0 {
		t.Fatalf("posts fetched %d times, size %d", src.posts, p.Size(th))
	}

	msgs, err := p.Course(ctx, messagesCourse)
	if err != nil {
		t.Fatal(err)
	}
	c := msgs.Resolve([]string{"Bob.md"})
	if c == nil {
		t.Fatalf("messages = %v", msgs.Names())
	}
	data, err := p.Generated(ctx, c)
	if err != nil || !strings.Contains(string(data), "## Bob, 1970-01-01 00:00") || !strings.Contains(string(data), "yo") {
		t.Fatalf("conversation = %q, %v", data, err)
	}
}

func TestProviderCachesAndDownloads(t *testing.T) {
	src := &fakeSrc{}
	p := NewProvider(src, time.Minute, t.TempDir())
	now := time.Unix(1000, 0)
	p.now = func() time.Time { return now }
	ctx := context.Background()

	id, ok, err := p.CourseID(ctx, "Math")
	if err != nil || !ok || id != 9 {
		t.Fatalf("CourseID = %d %v %v", id, ok, err)
	}
	for range 3 {
		if _, err := p.Course(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if src.contentsCalls != 1 {
		t.Fatalf("contents fetched %d times, want 1", src.contentsCalls)
	}
	now = now.Add(2 * time.Minute)
	root, _ := p.Course(ctx, id)
	if src.contentsCalls != 2 {
		t.Fatalf("expected refresh after TTL, calls = %d", src.contentsCalls)
	}

	n := root.Resolve([]string{"S", "m", "a.txt"})
	for range 2 {
		path, err := p.LocalFile(ctx, n)
		if err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(path); string(b) != "hello" {
			t.Fatalf("content = %q", b)
		}
	}
	if src.downloads != 1 {
		t.Fatalf("downloads = %d, want 1", src.downloads)
	}
}
