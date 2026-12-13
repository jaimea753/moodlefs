// Package vfs exposes Moodle courses as a read-only FUSE filesystem.
package vfs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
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
}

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
	dl       map[string]*sync.Mutex // per-file download locks
}

type courseList struct {
	names   []string
	ids     map[string]int64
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
	if p.userID == 0 {
		id, err := p.src.UserID(ctx)
		if err != nil {
			return p.staleList(err)
		}
		p.userID = id
	}
	cs, err := p.src.Courses(ctx, p.userID)
	if err != nil {
		return p.staleList(err)
	}
	names, ids := tree.Courses(cs)
	p.courses = &courseList{names: names, ids: ids, fetched: p.now()}
	return p.courses, nil
}

// staleList serves old data when a refresh fails, if there is any.
func (p *Provider) staleList(err error) (*courseList, error) {
	if p.courses != nil {
		return p.courses, nil
	}
	return nil, err
}

// Course returns the tree for a course, refreshing it when older than the TTL.
func (p *Provider) Course(ctx context.Context, id int64) (*tree.Node, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	ct := p.contents[id]
	if ct != nil && p.now().Sub(ct.fetched) < p.ttl {
		return ct.root, nil
	}
	secs, err := p.src.Contents(ctx, id)
	if err != nil {
		if ct != nil {
			return ct.root, nil
		}
		return nil, err
	}
	ct = &courseTree{root: tree.Course(secs), fetched: p.now()}
	p.contents[id] = ct
	return ct.root, nil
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
