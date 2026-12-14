package tree

import (
	"fmt"
	"html"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"moodlefs/internal/moodle"
)

// Names of the generated entries inside a course directory.
const (
	AnnouncementsDir = "_announcements"
	ForumsDir        = "_forums"
	GradesFile       = "_grades.md"
)

// ForumData is a forum together with its listed discussions.
type ForumData struct {
	Forum       moodle.Forum
	Discussions []moodle.Discussion
}

// Extras is the non-file content of a course.
type Extras struct {
	Forums []ForumData
	Grades []moodle.GradeItem
}

var (
	reBreak = regexp.MustCompile(`(?i)<\s*(br|/div|/li|/h[1-6]|/tr)\b[^>]*>`)
	rePara  = regexp.MustCompile(`(?i)<\s*/p\b[^>]*>`)
	reItem  = regexp.MustCompile(`(?i)<\s*li\b[^>]*>`)
	reTag   = regexp.MustCompile(`<[^>]*>`)
	reLines = regexp.MustCompile(`\n{3,}`)
)

// Text converts the HTML Moodle sends for posts and messages into plain text.
func Text(s string) string {
	s = rePara.ReplaceAllString(s, "\n\n")
	s = reBreak.ReplaceAllString(s, "\n")
	s = reItem.ReplaceAllString(s, "- ")
	s = reTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t\r")
	}
	return strings.TrimSpace(reLines.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}

func day(ts int64) string   { return time.Unix(ts, 0).UTC().Format("2006-01-02") }
func stamp(ts int64) string { return time.Unix(ts, 0).UTC().Format("2006-01-02 15:04") }

// fileName builds "<date> <title>.md", keeping the name well below NAME_MAX.
func fileName(ts int64, title string) string {
	title = Sanitize(Text(title))
	if utf8.RuneCountInString(title) > 80 {
		title = string([]rune(title)[:80])
	}
	return Sanitize(day(ts)+" "+title) + ".md"
}

func ensureDir(parent *Node, name string) *Node {
	if d := parent.Children[name]; d != nil && d.Dir {
		return d
	}
	d := newDir(name)
	add(parent, d)
	return d
}

// Attach adds announcements, forum discussions and grades to a course tree.
// Empty directories are not created.
func Attach(root *Node, ex Extras) {
	for _, fd := range ex.Forums {
		if len(fd.Discussions) == 0 {
			continue
		}
		var dir *Node
		if fd.Forum.Type == "news" {
			dir = ensureDir(root, AnnouncementsDir)
		} else {
			dir = ensureDir(ensureDir(root, ForumsDir), Sanitize(fd.Forum.Name))
		}
		for _, d := range fd.Discussions {
			n := &Node{
				Name:  fileName(d.Created, d.Subject),
				Mtime: time.Unix(d.TimeModified, 0),
			}
			if fd.Forum.Type == "news" {
				n.Data = renderPosts(d.Subject, []moodle.Post{{
					Subject: d.Subject, Message: d.Message, TimeCreated: d.Created,
					Author: struct {
						FullName string `json:"fullname"`
					}{d.Author},
				}})
				n.Size = int64(len(n.Data))
			} else {
				n.Gen, n.ID = GenThread, d.Discussion
			}
			add(dir, n)
		}
	}
	if len(ex.Grades) > 0 {
		data := RenderGrades(ex.Grades)
		add(root, &Node{Name: GradesFile, Data: data, Size: int64(len(data)), Mtime: gradesMtime(ex.Grades)})
	}
}

func gradesMtime(items []moodle.GradeItem) time.Time {
	var latest int64
	for _, it := range items {
		latest = max(latest, it.GradedAt)
	}
	return time.Unix(latest, 0)
}

// RenderGrades renders a grade report as a Markdown table.
func RenderGrades(items []moodle.GradeItem) []byte {
	var b strings.Builder
	b.WriteString("# Grades\n\n| Item | Grade | Range | Percentage |\n|---|---|---|---|\n")
	cell := func(s string) string {
		s = strings.ReplaceAll(Text(s), "\n", " ")
		if s == "" {
			return "-"
		}
		return strings.ReplaceAll(s, "|", `\|`)
	}
	for _, it := range items {
		name := it.ItemName
		if name == "" && it.ItemType == "course" {
			name = "Course total"
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", cell(name), cell(it.Grade), cell(it.Range), cell(it.Percentage))
	}
	for _, it := range items {
		if fb := Text(it.Feedback); fb != "" {
			name := it.ItemName
			if name == "" {
				name = "Course total"
			}
			fmt.Fprintf(&b, "\n## Feedback: %s\n\n%s\n", Text(name), fb)
		}
	}
	return []byte(b.String())
}

// RenderThread renders the posts of a forum discussion, oldest first.
// It returns the content and the time of the latest post.
func RenderThread(posts []moodle.Post) ([]byte, time.Time) {
	sorted := append([]moodle.Post(nil), posts...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].TimeCreated < sorted[j].TimeCreated })
	title := "Discussion"
	var latest int64
	for _, p := range sorted {
		if p.ParentID == 0 && p.Subject != "" {
			title = p.Subject
		}
		latest = max(latest, p.TimeCreated)
	}
	return renderPosts(title, sorted), time.Unix(latest, 0)
}

func renderPosts(title string, posts []moodle.Post) []byte {
	author := make(map[int64]string, len(posts))
	for _, p := range posts {
		author[p.ID] = p.Author.FullName
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n", Text(title))
	for _, p := range posts {
		fmt.Fprintf(&b, "\n## %s, %s", p.Author.FullName, stamp(p.TimeCreated))
		if to := author[p.ParentID]; p.ParentID != 0 && to != "" {
			fmt.Fprintf(&b, " (reply to %s)", to)
		}
		fmt.Fprintf(&b, "\n\n%s\n", Text(p.Message))
	}
	return []byte(b.String())
}

// Messages builds the tree of private conversations for user me.
func Messages(convs []moodle.Conversation, me int64) *Node {
	root := newDir("")
	for _, c := range convs {
		n := &Node{Name: Sanitize(conversationName(c, me)) + ".md", Gen: GenConversation, ID: c.ID}
		for _, m := range c.Messages {
			n.Mtime = time.Unix(max(n.Mtime.Unix(), m.TimeCreated), 0)
		}
		add(root, n)
	}
	return root
}

func conversationName(c moodle.Conversation, me int64) string {
	if c.Name != "" {
		return c.Name
	}
	var others []string
	for _, m := range c.Members {
		if m.ID != me {
			others = append(others, m.FullName)
		}
	}
	if len(others) == 0 {
		return fmt.Sprintf("conversation %d", c.ID)
	}
	return strings.Join(others, ", ")
}

// RenderConversation renders messages oldest first. It returns the content
// and the time of the latest message.
func RenderConversation(members []moodle.Member, msgs []moodle.Message, me int64) ([]byte, time.Time) {
	names := make(map[int64]string, len(members))
	var others []string
	for _, m := range members {
		names[m.ID] = m.FullName
		if m.ID != me {
			others = append(others, m.FullName)
		}
	}
	sorted := append([]moodle.Message(nil), msgs...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].TimeCreated < sorted[j].TimeCreated })
	var b strings.Builder
	fmt.Fprintf(&b, "# Conversation with %s\n", strings.Join(others, ", "))
	var latest int64
	for _, m := range sorted {
		who := names[m.UserFrom]
		switch {
		case m.UserFrom == me:
			who = "Me"
		case who == "":
			who = fmt.Sprintf("user %d", m.UserFrom)
		}
		fmt.Fprintf(&b, "\n## %s, %s\n\n%s\n", who, stamp(m.TimeCreated), Text(m.Text))
		latest = max(latest, m.TimeCreated)
	}
	return []byte(b.String()), time.Unix(latest, 0)
}
