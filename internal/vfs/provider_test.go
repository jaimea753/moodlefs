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

type fakeSrc struct{ contentsCalls, downloads int }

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
