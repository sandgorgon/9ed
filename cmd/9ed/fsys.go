// File access, in one place: a fileSystem is either osFS, the real
// filesystem, or nsFS, 9sh's namespace (see nsopen.go). Both answer
// every question the same way: the same errors for a missing file or a
// directory, the same atomic write, the same "already gone" removal.
//
// Paths given to nsFS are absolute namespace paths ("/local/foo.go",
// "/p/x"); paths given to osFS are OS paths. Which one a path belongs
// to is decided by the caller (see nsopen.go), never by trying one and
// falling back to the other here.

package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	p9 "github.com/sandgorgon/9p"
	"github.com/sandgorgon/9p/client"
)

// fileInfo is what Stat reports, the same shape for both backends.
// version is the namespace's Qid version (0 from the OS), which changes
// on every write even when the mtime's one-second resolution doesn't.
type fileInfo struct {
	isDir   bool
	perm    fs.FileMode
	size    int64
	modTime time.Time
	version uint32
}

// fileSystem is one place files live. A missing file is reported with
// an error wrapping fs.ErrNotExist by both backends.
type fileSystem interface {
	// Stat follows symlinks.
	Stat(path string) (fileInfo, error)
	// ReadFile fails with syscall.EISDIR on a directory.
	ReadFile(path string) ([]byte, error)
	ReadDir(path string) ([]dirEntry, error)
	// WriteFile replaces path atomically (a temp file renamed into
	// place), keeping an existing file's permissions.
	WriteFile(path string, data []byte) error
	// Remove deletes path; a path that is already gone is not an error.
	Remove(path string) error
}

// osFS is the real filesystem.
type osFS struct{}

func (osFS) Stat(path string) (fileInfo, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return fileInfo{}, err
	}
	return fileInfo{isDir: fi.IsDir(), perm: fi.Mode().Perm(), size: fi.Size(), modTime: fi.ModTime()}, nil
}

func (osFS) ReadFile(path string) ([]byte, error) { return os.ReadFile(path) }

func (osFS) ReadDir(path string) ([]dirEntry, error) {
	des, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	entries := make([]dirEntry, len(des))
	for i, de := range des {
		isDir := de.IsDir()
		// A symlink's DirEntry describes the link, not what it points
		// to; follow it, as Stat does, so a link to a directory lists
		// (and opens) as one. A dangling link stays a non-directory.
		if de.Type()&fs.ModeSymlink != 0 {
			if fi, err := os.Stat(filepath.Join(path, de.Name())); err == nil {
				isDir = fi.IsDir()
			}
		}
		entries[i] = dirEntry{name: de.Name(), isDir: isDir}
	}
	return entries, nil
}

func (osFS) WriteFile(path string, data []byte) error { return atomicWriteOS(path, data) }

func (osFS) Remove(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// errNoNamespace reports that no 9sh namespace could be reached: no
// $_9SH_UNIX_SOCK, or nothing answering on it.
var errNoNamespace = errors.New("no 9sh namespace reachable")

// nsFS is 9sh's namespace, over the socket named by $_9SH_UNIX_SOCK.
// It keeps one connection for the life of the process instead of
// dialing per call, so a directory check and the read that follows it
// see the same namespace. A call that fails because the connection
// dropped (not because the server refused it) redials once and retries.
// The variable is re-read on every call, and a changed value redials.
type nsFS struct {
	mu   sync.Mutex
	sock string
	c    *client.Client
	root *client.Fid
}

// namespace is the process's one nsFS.
var namespace = &nsFS{}

// available reports whether a namespace can be reached right now.
func (n *nsFS) available() bool {
	_, err := n.rootFid(false)
	return err == nil
}

// rootFid returns the attached root, dialing if there is no live
// connection (or fresh is set, after a transport failure).
func (n *nsFS) rootFid(fresh bool) (*client.Fid, error) {
	sock := os.Getenv(nsSockEnv)
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.c != nil && (fresh || sock != n.sock) {
		n.c.Close()
		n.c, n.root = nil, nil
	}
	if n.c != nil {
		return n.root, nil
	}
	if sock == "" {
		return nil, errNoNamespace
	}
	c, err := client.Dial("unix", sock)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errNoNamespace, err)
	}
	root, err := c.Attach("9ed", "")
	if err != nil {
		c.Close()
		return nil, fmt.Errorf("%w: %v", errNoNamespace, err)
	}
	n.sock, n.c, n.root = sock, c, root
	return root, nil
}

// do runs fn against the namespace root. If fn fails and the
// connection no longer answers either, the failure was the
// connection's rather than the file's: do redials and retries once.
// (The 9P client doesn't type its errors — a walk that stops partway
// is a plain "not found" error — so asking the connection is the only
// way to tell the two apart.)
func (n *nsFS) do(fn func(root *client.Fid) error) error {
	root, err := n.rootFid(false)
	if err != nil {
		return err
	}
	if err = fn(root); err == nil || alive(root) {
		return err
	}
	if root, err = n.rootFid(true); err != nil {
		return err
	}
	return fn(root)
}

// alive reports whether root's connection still answers a request.
func alive(root *client.Fid) bool {
	f, err := root.Walk()
	if err != nil {
		return false
	}
	f.Clunk()
	return true
}

// walkFailed is a failed Walk's error: the name isn't there. (If the
// connection failed instead, do finds that out and retries.)
func walkFailed(path string, err error) error {
	return fmt.Errorf("%s: %w (%v)", path, fs.ErrNotExist, err)
}

func (n *nsFS) Stat(path string) (fileInfo, error) {
	var info fileInfo
	err := n.do(func(root *client.Fid) error {
		f, err := root.Walk(splitElems(path)...)
		if err != nil {
			return walkFailed(path, err)
		}
		defer f.Clunk()
		st, err := f.Stat()
		if err != nil {
			return err
		}
		info = statInfo(st)
		return nil
	})
	return info, err
}

func statInfo(st p9.Stat) fileInfo {
	return fileInfo{
		isDir:   st.Mode.IsDir(),
		perm:    fs.FileMode(st.Mode & p9.DMPerm),
		size:    int64(st.Length),
		modTime: time.Unix(int64(st.Mtime), 0),
		version: st.Qid.Version,
	}
}

func (n *nsFS) ReadFile(path string) ([]byte, error) {
	var data []byte
	err := n.do(func(root *client.Fid) error {
		f, err := root.Walk(splitElems(path)...)
		if err != nil {
			return walkFailed(path, err)
		}
		defer f.Clunk()
		// A 9P directory can be opened and read like a file — the
		// "content" is its packed stat records — so os.ReadFile's
		// EISDIR is reproduced by hand, or a directory would open as a
		// buffer of binary garbage (and could be saved back over). A
		// failed Stat isn't taken as "not a directory": the open/read
		// below reports whatever is really wrong.
		if st, err := f.Stat(); err == nil && st.Mode.IsDir() {
			return fmt.Errorf("%s: %w", path, syscall.EISDIR)
		}
		file, err := f.OpenFile(p9.OREAD)
		if err != nil {
			return err
		}
		defer file.Close()
		data, err = io.ReadAll(file)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("nsopen: %w", err)
	}
	return data, nil
}

func (n *nsFS) ReadDir(path string) ([]dirEntry, error) {
	var entries []dirEntry
	err := n.do(func(root *client.Fid) error {
		f, err := root.Walk(splitElems(path)...)
		if err != nil {
			return walkFailed(path, err)
		}
		defer f.Clunk()
		dir, err := f.OpenFile(p9.OREAD)
		if err != nil {
			return err
		}
		defer dir.Close()
		stats, err := dir.ReadDir()
		if err != nil {
			return err
		}
		entries = make([]dirEntry, len(stats))
		for i, st := range stats {
			entries[i] = dirEntry{name: st.Name, isDir: st.Mode.IsDir()}
		}
		return nil
	})
	return entries, err
}

// WriteFile creates a temp file alongside path, writes it, then renames
// it into place with a Name-only WStat. dirfs (the usual backing for a
// 9sh bind of a real directory) implements that rename as os.Rename,
// which replaces an existing file atomically on POSIX — the same
// guarantee atomicWriteOS gives, carried over 9P.
func (n *nsFS) WriteFile(path string, data []byte) error {
	elems := splitElems(path)
	if len(elems) == 0 {
		return fmt.Errorf("nsopen: %s: not a file", path)
	}
	dir, name := elems[:len(elems)-1], elems[len(elems)-1]
	err := n.do(func(root *client.Fid) error {
		dirFid, err := root.Walk(dir...)
		if err != nil {
			return walkFailed(path, err)
		}
		perm := p9.Mode(0o644)
		if existing, err := dirFid.Walk(name); err == nil {
			if st, err := existing.Stat(); err == nil {
				perm = st.Mode & p9.DMPerm
			}
			existing.Clunk()
		}
		// CreateFile moves dirFid itself onto the new file (Tcreate's
		// semantics — see client.Fid.Create), so dirFid is used below
		// for the write and the rename, and every path out clunks it
		// exactly once: via Remove on failure, or the final Close.
		tmp, err := dirFid.CreateFile(fmt.Sprintf(".9ed-%d", rand.Int63()), perm, p9.OWRITE)
		if err != nil {
			dirFid.Clunk()
			return err
		}
		if _, err := tmp.Write(data); err != nil {
			dirFid.Remove()
			return err
		}
		if err := dirFid.WStat(p9.Stat{
			Mode:   p9.Mode(^uint32(0)), // don't touch
			Length: ^uint64(0),          // don't touch
			Name:   name,
		}); err != nil {
			dirFid.Remove()
			return err
		}
		return tmp.Close()
	})
	if err != nil {
		return fmt.Errorf("nsopen: %s: %w", path, err)
	}
	return nil
}

func (n *nsFS) Remove(path string) error {
	err := n.do(func(root *client.Fid) error {
		f, err := root.Walk(splitElems(path)...)
		if err != nil {
			return walkFailed(path, err)
		}
		return f.Remove() // clunks f either way
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil // nothing there to remove
	}
	if err != nil {
		return fmt.Errorf("nsopen: %s: %w", path, err)
	}
	return nil
}
