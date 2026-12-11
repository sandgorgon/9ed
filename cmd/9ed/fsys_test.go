package main

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	p9 "github.com/sandgorgon/9p"
	"github.com/sandgorgon/9p/examples/dirfs"
	"github.com/sandgorgon/9p/server"
)

// startTestNamespace serves a dirfs rooted at parent over a Unix socket
// (standing in for 9sh's namespace socket — see fsys.go's file comment)
// and sets $_9SH_UNIX_SOCK to it for the duration of the test. parent
// must already contain a "local" subdirectory: production 9sh binds its
// own cwd at /local (see 9sh's cmd/9sh/main.go bootstrap), so a
// dirfs-rooted-one-level-up-with-a-"local"-child reproduces exactly that
// layout without depending on 9sh's own ns package.
func startTestNamespace(t *testing.T, parent string) {
	t.Helper()
	fs, err := dirfs.New(parent)
	if err != nil {
		t.Fatal(err)
	}
	serveTestNamespace(t, fs)
}

// serveTestNamespace serves fs as the namespace for the duration of the
// test.
func serveTestNamespace(t *testing.T, fs server.FileSystem) {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "9sh.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &server.Server{FS: fs}
	go srv.Serve(l)
	t.Cleanup(func() { l.Close() })
	t.Setenv(nsSockEnv, sock)
}

// TestFileSystemConformance runs the same operations against both
// backends: each answers every question the same way.
func TestFileSystemConformance(t *testing.T) {
	parent := t.TempDir()
	local := filepath.Join(parent, "local")
	if err := os.MkdirAll(filepath.Join(local, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	startTestNamespace(t, parent)

	backends := []struct {
		name string
		fsys fileSystem
		dir  string // the same real directory, as that backend names it
	}{
		{"os", osFS{}, local},
		{"namespace", namespace, "/local"},
	}
	for _, b := range backends {
		t.Run(b.name, func(t *testing.T) {
			p := func(name string) string { return b.dir + "/" + name }
			file := p(b.name + ".txt")

			if _, err := b.fsys.Stat(file); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("Stat(missing) error = %v, want fs.ErrNotExist", err)
			}
			if _, err := b.fsys.ReadFile(file); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("ReadFile(missing) error = %v, want fs.ErrNotExist", err)
			}
			if err := b.fsys.WriteFile(file, []byte("one\n")); err != nil {
				t.Fatalf("WriteFile(new): %v", err)
			}
			if err := os.Chmod(filepath.Join(local, b.name+".txt"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := b.fsys.WriteFile(file, []byte("two\n")); err != nil {
				t.Fatalf("WriteFile(existing): %v", err)
			}
			if data, err := b.fsys.ReadFile(file); err != nil || string(data) != "two\n" {
				t.Fatalf("ReadFile = %q, %v; want %q", data, err, "two\n")
			}
			info, err := b.fsys.Stat(file)
			if err != nil || info.isDir || info.size != 4 || info.perm != 0o600 {
				t.Fatalf("Stat(file) = %+v, %v; want a 4-byte 0600 file", info, err)
			}
			if info, err := b.fsys.Stat(p("sub")); err != nil || !info.isDir {
				t.Fatalf("Stat(sub) = %+v, %v; want a directory", info, err)
			}
			if _, err := b.fsys.ReadFile(p("sub")); !errors.Is(err, syscall.EISDIR) {
				t.Fatalf("ReadFile(dir) error = %v, want EISDIR", err)
			}
			entries, err := b.fsys.ReadDir(b.dir)
			if err != nil {
				t.Fatalf("ReadDir: %v", err)
			}
			found := map[string]bool{}
			for _, e := range entries {
				found[e.name] = e.isDir
			}
			if isDir, ok := found["sub"]; !ok || !isDir {
				t.Errorf("ReadDir: sub missing or not a directory: %v", found)
			}
			// The write's temp file is renamed into place, never left behind.
			if des, err := os.ReadDir(local); err == nil {
				for _, de := range des {
					if strings.HasPrefix(de.Name(), ".9ed-") {
						t.Errorf("stray temp file %s after WriteFile", de.Name())
					}
				}
			}
			if err := b.fsys.Remove(file); err != nil {
				t.Fatalf("Remove: %v", err)
			}
			if err := b.fsys.Remove(file); err != nil {
				t.Fatalf("Remove(already gone) = %v, want nil", err)
			}
		})
	}
}

// TestNamespaceRedialsAfterDrop: a dropped connection is replaced on
// the next call instead of failing it.
func TestNamespaceRedialsAfterDrop(t *testing.T) {
	parent := t.TempDir()
	if err := os.MkdirAll(filepath.Join(parent, "local"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parent, "local", "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	startTestNamespace(t, parent)

	if _, err := namespace.ReadFile("/local/a.txt"); err != nil {
		t.Fatalf("first read: %v", err)
	}
	namespace.mu.Lock()
	namespace.c.Close() // the connection drops under us
	namespace.mu.Unlock()
	if data, err := namespace.ReadFile("/local/a.txt"); err != nil || string(data) != "a\n" {
		t.Fatalf("read after the connection dropped = %q, %v; want a redial and %q", data, err, "a\n")
	}
}

// TestNamespaceUnavailable: with no socket, the namespace says so.
func TestNamespaceUnavailable(t *testing.T) {
	t.Setenv(nsSockEnv, "")
	if namespace.available() {
		t.Fatal("available() = true with no $_9SH_UNIX_SOCK")
	}
	if _, err := namespace.Stat("/local"); !errors.Is(err, errNoNamespace) {
		t.Fatalf("Stat error = %v, want errNoNamespace", err)
	}
}

// TestNamespaceRootIsNotAFile: writing "/" in the namespace is refused,
// not attempted as a file at the root.
func TestNamespaceRootIsNotAFile(t *testing.T) {
	parent := t.TempDir()
	startTestNamespace(t, parent)
	if err := namespace.WriteFile("/", []byte("x")); err == nil {
		t.Error("WriteFile(\"/\") succeeded, want an error")
	}
}

// wstatRecorder wraps a FileSystem and records every wstat sent to it.
type wstatRecorder struct {
	server.FileSystem
	wstats chan p9.Stat
}

func (r *wstatRecorder) Attach(ctx context.Context, uname, aname string) (server.File, error) {
	f, err := r.FileSystem.Attach(ctx, uname, aname)
	return r.wrap(f, err)
}

func (r *wstatRecorder) wrap(f server.File, err error) (server.File, error) {
	if err != nil {
		return nil, err
	}
	return &recordedFile{File: f, r: r}, nil
}

type recordedFile struct {
	server.File
	r *wstatRecorder
}

func (f *recordedFile) WStat(ctx context.Context, st p9.Stat) error {
	f.r.wstats <- st
	return f.File.WStat(ctx, st)
}

func (f *recordedFile) Walk(ctx context.Context, name string) (server.File, error) {
	return f.r.wrap(f.File.Walk(ctx, name))
}

func (f *recordedFile) Create(ctx context.Context, name string, perm, mode p9.Mode) (server.File, error) {
	return f.r.wrap(f.File.Create(ctx, name, perm, mode))
}

func (f *recordedFile) Clone(ctx context.Context) (server.File, error) {
	c, ok := f.File.(server.Cloner)
	if !ok {
		return nil, errors.New("not a Cloner")
	}
	return f.r.wrap(c.Clone(ctx))
}

// TestNamespaceSaveChangesOnlyTheName: the rename that puts a saved
// file in place sends 9P's "don't touch" value in every field but the
// name. A zero there is a real value: a zero Mtime makes the server
// date the saved file 1970-01-01.
func TestNamespaceSaveChangesOnlyTheName(t *testing.T) {
	parent := t.TempDir()
	if err := os.MkdirAll(filepath.Join(parent, "local"), 0o755); err != nil {
		t.Fatal(err)
	}
	fs, err := dirfs.New(parent)
	if err != nil {
		t.Fatal(err)
	}
	rec := &wstatRecorder{FileSystem: fs, wstats: make(chan p9.Stat, 16)}
	serveTestNamespace(t, rec)

	if err := namespace.WriteFile("/local/a.txt", []byte("a\n")); err != nil {
		t.Fatal(err)
	}
	close(rec.wstats)
	var got []p9.Stat
	for st := range rec.wstats {
		got = append(got, st)
	}
	want := renameStat("a.txt")
	if len(got) != 1 || got[0] != want {
		t.Fatalf("wstats sent = %+v; want one, %+v", got, want)
	}
	if want.Mtime != ^uint32(0) || want.Atime != ^uint32(0) || want.Qid.Path != ^uint64(0) || want.Uid != "" {
		t.Errorf("renameStat = %+v; want every field but Name left alone", want)
	}
}
