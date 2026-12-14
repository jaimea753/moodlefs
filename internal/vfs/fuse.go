package vfs

import (
	"context"
	"os"
	"syscall"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"

	"moodlefs/internal/tree"
)

// node is a directory (or file) of the mounted filesystem. A node is
// identified by the course it belongs to (0 = the root listing) and the
// path below the course; the data itself is looked up on demand, so nodes
// never go stale.
type node struct {
	fs.Inode
	p      *Provider
	course int64
	path   []string
}

var (
	_ fs.NodeLookuper  = (*node)(nil)
	_ fs.NodeReaddirer = (*node)(nil)
	_ fs.NodeGetattrer = (*node)(nil)
	_ fs.NodeOpener    = (*node)(nil)
	_ fs.NodeReader    = (*node)(nil)
)

// NewRoot returns the root node of the filesystem.
func NewRoot(p *Provider) fs.InodeEmbedder { return &node{p: p} }

func errno(err error) syscall.Errno {
	if err == nil {
		return 0
	}
	if e, ok := err.(syscall.Errno); ok {
		return e
	}
	return syscall.EIO
}

// target resolves n to its tree node; nil with ENOENT if it vanished.
// For the root listing it returns (nil, 0).
func (n *node) target(ctx context.Context) (*tree.Node, syscall.Errno) {
	if n.course == 0 {
		return nil, 0
	}
	root, err := n.p.Course(ctx, n.course)
	if err != nil {
		return nil, errno(err)
	}
	t := root.Resolve(n.path)
	if t == nil {
		return nil, syscall.ENOENT
	}
	return t, 0
}

func (n *node) fill(a *fuse.Attr, t *tree.Node) {
	if t == nil || t.Dir {
		a.Mode = syscall.S_IFDIR | 0o555
		if t != nil {
			a.Mtime = uint64(t.Mtime.Unix())
		}
		return
	}
	a.Mode = syscall.S_IFREG | 0o444
	a.Size = uint64(n.p.Size(t))
	a.Mtime = uint64(t.Mtime.Unix())
	a.Ctime = a.Mtime
}

func (n *node) Getattr(ctx context.Context, _ fs.FileHandle, out *fuse.AttrOut) syscall.Errno {
	t, e := n.target(ctx)
	if e != 0 {
		return e
	}
	n.fill(&out.Attr, t)
	return 0
}

func (n *node) Readdir(ctx context.Context) (fs.DirStream, syscall.Errno) {
	var entries []fuse.DirEntry
	if n.course == 0 {
		names, err := n.p.CourseNames(ctx)
		if err != nil {
			return nil, errno(err)
		}
		for _, name := range names {
			entries = append(entries, fuse.DirEntry{Name: name, Mode: syscall.S_IFDIR})
		}
		entries = append(entries, fuse.DirEntry{Name: tree.MessagesDir, Mode: syscall.S_IFDIR})
		return fs.NewListDirStream(entries), 0
	}
	t, e := n.target(ctx)
	if e != 0 {
		return nil, e
	}
	if !t.Dir {
		return nil, syscall.ENOTDIR
	}
	for _, name := range t.Names() {
		mode := uint32(syscall.S_IFREG)
		if t.Children[name].Dir {
			mode = syscall.S_IFDIR
		}
		entries = append(entries, fuse.DirEntry{Name: name, Mode: mode})
	}
	return fs.NewListDirStream(entries), 0
}

func (n *node) Lookup(ctx context.Context, name string, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	var child *node
	var ct *tree.Node
	if n.course == 0 {
		id := messagesCourse
		if name != tree.MessagesDir {
			var ok bool
			var err error
			id, ok, err = n.p.CourseID(ctx, name)
			if err != nil {
				return nil, errno(err)
			}
			if !ok {
				return nil, syscall.ENOENT
			}
		}
		child = &node{p: n.p, course: id}
	} else {
		t, e := n.target(ctx)
		if e != 0 {
			return nil, e
		}
		if !t.Dir {
			return nil, syscall.ENOTDIR
		}
		ct = t.Children[name]
		if ct == nil {
			return nil, syscall.ENOENT
		}
		path := append(append([]string(nil), n.path...), name)
		child = &node{p: n.p, course: n.course, path: path}
	}
	n.fill(&out.Attr, ct)
	mode := uint32(syscall.S_IFDIR)
	if ct != nil && !ct.Dir {
		mode = syscall.S_IFREG
	}
	// Reuse the existing inode for this name when its kind is unchanged.
	if existing := n.GetChild(name); existing != nil && existing.Mode()&syscall.S_IFMT == mode {
		return existing, 0
	}
	return n.NewInode(ctx, child, fs.StableAttr{Mode: mode}), 0
}

// fileHandle reads either from the local cached copy of a downloaded file
// (f) or from the in-memory content of a generated one (data).
type fileHandle struct {
	f    *os.File
	data []byte
}

func (h *fileHandle) Release(context.Context) syscall.Errno {
	if h.f == nil {
		return 0
	}
	return errno(h.f.Close())
}

func (n *node) Open(ctx context.Context, flags uint32) (fs.FileHandle, uint32, syscall.Errno) {
	if flags&(syscall.O_WRONLY|syscall.O_RDWR) != 0 {
		return nil, 0, syscall.EROFS
	}
	t, e := n.target(ctx)
	if e != 0 {
		return nil, 0, e
	}
	if t == nil || t.Dir {
		return nil, 0, syscall.EISDIR
	}
	if t.Generated() {
		data, err := n.p.Generated(ctx, t)
		if err != nil {
			return nil, 0, errno(err)
		}
		// Direct I/O: the reported size may be 0 until the file was loaded once.
		return &fileHandle{data: data}, fuse.FOPEN_DIRECT_IO, 0
	}
	path, err := n.p.LocalFile(ctx, t)
	if err != nil {
		return nil, 0, errno(err)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, errno(err)
	}
	return &fileHandle{f: f}, fuse.FOPEN_KEEP_CACHE, 0
}

func (n *node) Read(ctx context.Context, fh fs.FileHandle, dest []byte, off int64) (fuse.ReadResult, syscall.Errno) {
	h, ok := fh.(*fileHandle)
	if !ok {
		return nil, syscall.EBADF
	}
	if h.f == nil {
		if off >= int64(len(h.data)) {
			return fuse.ReadResultData(nil), 0
		}
		end := min(off+int64(len(dest)), int64(len(h.data)))
		return fuse.ReadResultData(h.data[off:end]), 0
	}
	return fuse.ReadResultFd(h.f.Fd(), off, len(dest)), 0
}
