// Package vfs exposes Moodle courses as a read-only FUSE filesystem.
package vfs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"moodlefs/internal/moodle"
	"moodlefs/internal/tree"
)

// Source is the subset of moodle.Client the filesystem needs.
type Source interface {
	UserID(ctx context.Context) (int64, error)
	Courses(ctx context.Context, userID int64) ([]moodle.Course, error)
	Contents(ctx context.Context, courseID int64) ([]moodle.Section, error)
	Download(ctx context.Context, fileURL string) (io.ReadCloser, error)
	Forums(ctx context.Context, courseID int64) ([]moodle.Forum, error)
	ForumDiscussions(ctx context.Context, forumID int64) ([]moodle.Discussion, error)
	DiscussionPosts(ctx context.Context, discussionID int64) ([]moodle.Post, error)
	GradeItems(ctx context.Context, courseID, userID int64) ([]moodle.GradeItem, error)
	Conversations(ctx context.Context, userID int64) ([]moodle.Conversation, error)
	ConversationMessages(ctx context.Context, userID, convID int64) ([]moodle.Member, []moodle.Message, error)
}

// messagesCourse is the pseudo course id of the top-level _messages directory.
const messagesCourse int64 = -1

// Provider caches course metadata (with a TTL) and downloaded files (on disk).
type Provider struct {
	src      Source
	ttl      time.Duration
	cacheDir string
	now      func() time.Time

	mu       sync.Mutex
	userID   int64
	courses  *courseList
	contents map[int64]*courseTree
	gen      map[string]*genEntry   // rendered generated files
	dl       map[string]*sync.Mutex // per-file download locks
}

type courseList struct {
	names   []string
	ids     map[string]int64
	fetched time.Time
}

type genEntry struct {
	data    []byte
	fetched time.Time
}

type courseTree struct {
	root    *tree.Node
	fetched time.Time
}

func NewProvider(src Source, ttl time.Duration, cacheDir string) *Provider {
	return &Provider{
		src: src, ttl: ttl, cacheDir: cacheDir, now: time.Now,
		contents: map[int64]*courseTree{},
		gen:      map[string]*genEntry{},
		dl:       map[string]*sync.Mutex{},
	}
}

// CourseNames lists the top-level course directories.
func (p *Provider) CourseNames(ctx context.Context) ([]string, error) {
	cl, err := p.courseList(ctx)
	if err != nil {
		return nil, err
	}
	return cl.names, nil
}

// CourseID maps a top-level directory name to a course id.
func (p *Provider) CourseID(ctx context.Context, name string) (int64, bool, error) {
	cl, err := p.courseList(ctx)
	if err != nil {
		return 0, false, err
	}
	id, ok := cl.ids[name]
	return id, ok, nil
}

func (p *Provider) courseList(ctx context.Context) (*courseList, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.courses != nil && p.now().Sub(p.courses.fetched) < p.ttl {
		return p.courses, nil
	}
	uid, err := p.userIDLocked(ctx)
	if err != nil {
		return p.staleList(err)
	}
	cs, err := p.src.Courses(ctx, uid)
	if err != nil {
		return p.staleList(err)
	}
	names, ids := tree.Courses(cs)
	p.courses = &courseList{names: names, ids: ids, fetched: p.now()}
	return p.courses, nil
}

// userIDLocked returns the token owner's id; p.mu must be held.
func (p *Provider) userIDLocked(ctx context.Context) (int64, error) {
	if p.userID == 0 {
		id, err := p.src.UserID(ctx)
		if err != nil {
			return 0, err
		}
		p.userID = id
	}
	return p.userID, nil
}

func (p *Provider) user(ctx context.Context) (int64, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.userIDLocked(ctx)
}

// staleList serves old data when a refresh fails, if there is any.
func (p *Provider) staleList(err error) (*courseList, error) {
	if p.courses != nil {
		return p.courses, nil
	}
	return nil, err
}

// Course returns the tree for a course, refreshing it when older than the TTL.
// The pseudo course messagesCourse holds the private conversations.
func (p *Provider) Course(ctx context.Context, id int64) (*tree.Node, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	ct := p.contents[id]
	if ct != nil && p.now().Sub(ct.fetched) < p.ttl {
		return ct.root, nil
	}
	var root *tree.Node
	var err error
	if id == messagesCourse {
		root, err = p.buildMessages(ctx)
	} else {
		root, err = p.buildCourse(ctx, id)
	}
	if err != nil {
		if ct != nil {
			return ct.root, nil
		}
		return nil, err
	}
	ct = &courseTree{root: root, fetched: p.now()}
	p.contents[id] = ct
	return ct.root, nil
}

// buildCourse fetches the files plus announcements, forums and grades.
// Only the files are required: if an extra cannot be fetched (feature
// disabled on the site, function not allowed for the token) it is left out.
func (p *Provider) buildCourse(ctx context.Context, id int64) (*tree.Node, error) {
	secs, err := p.src.Contents(ctx, id)
	if err != nil {
		return nil, err
	}
	root := tree.Course(secs)
	var ex tree.Extras
	forums, err := p.src.Forums(ctx, id)
	if err != nil {
		log.Printf("course %d: forums: %v", id, err)
	}
	for _, f := range forums {
		ds, err := p.src.ForumDiscussions(ctx, f.ID)
		if err != nil {
			log.Printf("course %d: forum %d: %v", id, f.ID, err)
			continue
		}
		ex.Forums = append(ex.Forums, tree.ForumData{Forum: f, Discussions: ds})
	}
	if uid, err := p.userIDLocked(ctx); err != nil {
		log.Printf("course %d: grades: %v", id, err)
	} else if ex.Grades, err = p.src.GradeItems(ctx, id, uid); err != nil {
		log.Printf("course %d: grades: %v", id, err)
	}
	tree.Attach(root, ex)
	return root, nil
}

func (p *Provider) buildMessages(ctx context.Context) (*tree.Node, error) {
	uid, err := p.userIDLocked(ctx)
	if err != nil {
		return nil, err
	}
	convs, err := p.src.Conversations(ctx, uid)
	if err != nil {
		return nil, err
	}
	return tree.Messages(convs, uid), nil
}

func genKey(n *tree.Node) string { return fmt.Sprintf("%d/%d", n.Gen, n.ID) }

// Generated returns the content of a generated file, loading and caching it
// (for the TTL) when it is rendered on demand. If a refresh fails the last
// copy is served.
func (p *Provider) Generated(ctx context.Context, n *tree.Node) ([]byte, error) {
	if n.Gen == tree.GenNone {
		return n.Data, nil
	}
	key := genKey(n)
	p.mu.Lock()
	e := p.gen[key]
	p.mu.Unlock()
	if e != nil && p.now().Sub(e.fetched) < p.ttl {
		return e.data, nil
	}
	data, err := p.render(ctx, n)
	if err != nil {
		if e != nil {
			return e.data, nil
		}
		return nil, err
	}
	p.mu.Lock()
	p.gen[key] = &genEntry{data: data, fetched: p.now()}
	p.mu.Unlock()
	return data, nil
}

func (p *Provider) render(ctx context.Context, n *tree.Node) ([]byte, error) {
	switch n.Gen {
	case tree.GenThread:
		posts, err := p.src.DiscussionPosts(ctx, n.ID)
		if err != nil {
			return nil, err
		}
		data, _ := tree.RenderThread(posts)
		return data, nil
	case tree.GenConversation:
		uid, err := p.user(ctx)
		if err != nil {
			return nil, err
		}
		members, msgs, err := p.src.ConversationMessages(ctx, uid, n.ID)
		if err != nil {
			return nil, err
		}
		data, _ := tree.RenderConversation(members, msgs, uid)
		return data, nil
	}
	return nil, fmt.Errorf("unknown generated file kind %d", n.Gen)
}

// Size is the size of a file node. Lazily generated files report the size of
// their cached copy, or 0 until they have been loaded once.
func (p *Provider) Size(n *tree.Node) int64 {
	if n.Gen == tree.GenNone {
		return n.Size
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if e := p.gen[genKey(n)]; e != nil {
		return int64(len(e.data))
	}
	return 0
}

// LocalFile returns the path of a downloaded copy of n, fetching it if needed.
// Cache entries are keyed by URL and modification time, so updated files are
// fetched again.
func (p *Provider) LocalFile(ctx context.Context, n *tree.Node) (string, error) {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d", n.URL, n.Mtime.Unix())))
	key := hex.EncodeToString(sum[:])
	path := filepath.Join(p.cacheDir, key[:2], key)

	p.mu.Lock()
	lock := p.dl[key]
	if lock == nil {
		lock = &sync.Mutex{}
		p.dl[key] = lock
	}
	p.mu.Unlock()
	lock.Lock()
	defer lock.Unlock()

	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	body, err := p.src.Download(ctx, n.URL)
	if err != nil {
		return "", err
	}
	defer body.Close()
	tmp, err := os.CreateTemp(filepath.Dir(path), "dl-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, body); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return "", err
	}
	return path, nil
}
