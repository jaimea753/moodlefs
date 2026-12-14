package tree

import (
	"reflect"
	"testing"

	"moodlefs/internal/moodle"
)

func file(name, path string) moodle.Content {
	return moodle.Content{Type: "file", FileName: name, FilePath: path, FileSize: 3, FileURL: "http://x/" + name, TimeModified: 100}
}

func TestCourseSkipsQuizSurveyAndNonFiles(t *testing.T) {
	root := Course([]moodle.Section{{
		Name: "Week 1",
		Modules: []moodle.Module{
			{Name: "Slides", ModName: "resource", Contents: []moodle.Content{file("a.pdf", "/")}},
			{Name: "Midterm", ModName: "quiz", Contents: []moodle.Content{file("q.pdf", "/")}},
			{Name: "Feedback", ModName: "survey", Contents: []moodle.Content{file("s.pdf", "/")}},
			{Name: "Link", ModName: "url", Contents: []moodle.Content{{Type: "url", FileURL: "http://y"}}},
			{Name: "Label", ModName: "label"},
		},
	}, {Name: "Empty"}})
	if got, want := root.Names(), []string{"Week 1"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("sections = %v, want %v", got, want)
	}
	week := root.Children["Week 1"]
	if got, want := week.Names(), []string{"Slides"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("modules = %v, want %v", got, want)
	}
	f := root.Resolve([]string{"Week 1", "Slides", "a.pdf"})
	if f == nil || f.Dir || f.Size != 3 {
		t.Fatalf("file node = %+v", f)
	}
}

func TestFolderSubdirsAndCollisions(t *testing.T) {
	root := Course([]moodle.Section{{
		Name: "S/1",
		Modules: []moodle.Module{{
			Name: "Folder", ModName: "folder",
			Contents: []moodle.Content{
				file("a.txt", "/sub/dir/"), file("a.txt", "/sub/dir/"), file("b.txt", "/"),
			},
		}},
	}})
	if root.Children["S_1"] == nil {
		t.Fatalf("slash not sanitized: %v", root.Names())
	}
	dir := root.Resolve([]string{"S_1", "Folder", "sub", "dir"})
	if dir == nil || !reflect.DeepEqual(dir.Names(), []string{"a (2).txt", "a.txt"}) {
		t.Fatalf("dir = %+v", dir)
	}
	if root.Resolve([]string{"S_1", "Folder", "b.txt"}) == nil {
		t.Fatal("missing b.txt")
	}
}

func TestSanitize(t *testing.T) {
	for in, want := range map[string]string{"": "_", "..": "_..", "a/b": "a_b", " x ": "x"} {
		if got := Sanitize(in); got != want {
			t.Errorf("Sanitize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCoursesDuplicateNames(t *testing.T) {
	names, ids := Courses([]moodle.Course{{ID: 1, FullName: "Math"}, {ID: 2, FullName: "Math"}})
	if !reflect.DeepEqual(names, []string{"Math", "Math (2)"}) || ids["Math (2)"] != 2 {
		t.Fatalf("names=%v ids=%v", names, ids)
	}
}

func TestText(t *testing.T) {
	got := Text("<p>Hello &amp; <b>bye</b></p><p>Next<br>line</p><ul><li>a</li><li>b</li></ul>")
	want := "Hello & bye\n\nNext\nline\n\n- a\n- b"
	if got != want {
		t.Fatalf("Text = %q, want %q", got, want)
	}
}

func TestAttachSkipsEmptyAndNamesFiles(t *testing.T) {
	root := Course(nil)
	Attach(root, Extras{Forums: []ForumData{
		{Forum: moodle.Forum{Type: "news", Name: "News"}},
		{Forum: moodle.Forum{Type: "general", Name: "A/B"}, Discussions: []moodle.Discussion{{Discussion: 7, Subject: "x/y", Created: 0}}},
	}})
	if got, want := root.Names(), []string{ForumsDir}; !reflect.DeepEqual(got, want) {
		t.Fatalf("root = %v, want %v", got, want)
	}
	f := root.Resolve([]string{ForumsDir, "A_B", "1970-01-01 x_y.md"})
	if f == nil || f.Gen != GenThread || f.ID != 7 {
		t.Fatalf("thread node = %+v", f)
	}
}

func TestCoursesAvoidMessagesDir(t *testing.T) {
	names, _ := Courses([]moodle.Course{{ID: 4, FullName: MessagesDir}})
	if names[0] == MessagesDir {
		t.Fatalf("course shadows %s", MessagesDir)
	}
}
