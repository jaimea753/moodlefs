// Package tree turns Moodle course contents into an in-memory directory tree.
package tree

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"moodlefs/internal/moodle"
)

// Node is a directory or file in the virtual tree.
type Node struct {
	Name     string
	Dir      bool
	Size     int64
	Mtime    time.Time
	URL      string // download URL for files
	Data     []byte // content of generated files without Gen
	Gen      GenKind
	ID       int64 // what Gen loads: discussion or conversation id
	Children map[string]*Node
}

// GenKind says how the content of a generated file is loaded on demand.
type GenKind int

const (
	GenNone         GenKind = iota // Data holds the content
	GenThread                      // forum discussion; ID is the discussion id
	GenConversation                // private conversation; ID is the conversation id
)

// Generated reports whether a file's content is rendered by moodlefs
// instead of downloaded from Moodle.
func (n *Node) Generated() bool { return !n.Dir && n.URL == "" }

// MessagesDir is the top-level directory holding private conversations.
const MessagesDir = "_messages"

func newDir(name string) *Node {
	return &Node{Name: name, Dir: true, Children: map[string]*Node{}}
}

// Names returns the child names in sorted order.
func (n *Node) Names() []string {
	names := make([]string, 0, len(n.Children))
	for k := range n.Children {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

// Resolve walks path (a list of names) below n; it returns nil if absent.
func (n *Node) Resolve(path []string) *Node {
	cur := n
	for _, p := range path {
		if cur == nil || !cur.Dir {
			return nil
		}
		cur = cur.Children[p]
	}
	return cur
}

// SkippedModules are activity types that are not exposed.
var SkippedModules = map[string]bool{"quiz": true, "survey": true}

// Sanitize makes s safe to use as a single path component.
func Sanitize(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '/' || r == 0 || r < 0x20 {
			return '_'
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if s == "" || s == "." || s == ".." {
		return "_" + s
	}
	return s
}

// add inserts child under dir, disambiguating name collisions with " (n)".
func add(dir, child *Node) {
	base := child.Name
	name := base
	for i := 2; dir.Children[name] != nil; i++ {
		if child.Dir || !strings.Contains(base, ".") {
			name = fmt.Sprintf("%s (%d)", base, i)
		} else {
			ext := base[strings.LastIndex(base, "."):]
			name = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(base, ext), i, ext)
		}
	}
	child.Name = name
	dir.Children[name] = child
}

// subdir returns (creating as needed) the directory for a Moodle filepath
// such as "/a/b/" below dir.
func subdir(dir *Node, filepath string) *Node {
	for _, part := range strings.Split(filepath, "/") {
		if part == "" {
			continue
		}
		part = Sanitize(part)
		next := dir.Children[part]
		if next == nil || !next.Dir {
			next = newDir(part)
			add(dir, next)
		}
		dir = next
	}
	return dir
}

// Course builds the tree of one course: section/module/file.
// Quizzes, surveys, and modules without downloadable files are omitted.
func Course(sections []moodle.Section) *Node {
	root := newDir("")
	for _, s := range sections {
		sdir := newDir(Sanitize(s.Name))
		for _, m := range s.Modules {
			if SkippedModules[m.ModName] {
				continue
			}
			mdir := newDir(Sanitize(m.Name))
			for _, c := range m.Contents {
				if c.Type != "file" || c.FileName == "" || c.FileURL == "" {
					continue
				}
				d := subdir(mdir, c.FilePath)
				add(d, &Node{
					Name:  Sanitize(c.FileName),
					Size:  c.FileSize,
					Mtime: time.Unix(c.TimeModified, 0),
					URL:   c.FileURL,
				})
			}
			if len(mdir.Children) > 0 {
				add(sdir, mdir)
			}
		}
		if len(sdir.Children) > 0 {
			add(root, sdir)
		}
	}
	return root
}

// Courses builds the top-level listing; each entry is a (lazy) course dir.
// The returned map gives the course id for each directory name.
func Courses(courses []moodle.Course) (names []string, ids map[string]int64) {
	ids = map[string]int64{}
	for _, c := range courses {
		name := Sanitize(c.FullName)
		if c.FullName == "" {
			name = Sanitize(c.ShortName)
		}
		if _, dup := ids[name]; dup || name == MessagesDir {
			name = fmt.Sprintf("%s (%d)", name, c.ID)
		}
		ids[name] = c.ID
		names = append(names, name)
	}
	sort.Strings(names)
	return names, ids
}
