package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// nsTestTree serves parent as the namespace root, with parent/local
// standing in for 9sh's /local (its launch directory) and parent/p for
// a user's bind. Returns parent.
func nsTestTree(t *testing.T, files map[string]string) string {
	t.Helper()
	files["local/.keep"] = ""
	files["p/.keep"] = ""
	parent := writeTree(t, files)
	startTestNamespace(t, parent)
	return parent
}

// TestRelativePathFollowsCd is the bug that started this: under 9sh,
// cd("sub") moves the job's working directory but /local stays at the
// launch directory, so `9ed foo.go` used to open the launch directory's
// foo.go. A relative path is now an OS path from the working directory.
func TestRelativePathFollowsCd(t *testing.T) {
	parent := nsTestTree(t, map[string]string{
		"local/foo.go":     "launch dir\n",
		"local/sub/foo.go": "after cd\n",
	})
	t.Chdir(filepath.Join(parent, "local", "sub")) // what cd("sub") does to the job

	loc := resolveArg("foo.go")
	if loc.ns || loc.path != filepath.Join(parent, "local", "sub", "foo.go") {
		t.Fatalf("resolveArg(foo.go) = %+v, want the OS file in the working directory", loc)
	}
	if data, err := loc.fsys().ReadFile(loc.path); err != nil || string(data) != "after cd\n" {
		t.Errorf("read %q, %v; want sub/foo.go's content", data, err)
	}
}

func TestResolveAbs(t *testing.T) {
	nsTestTree(t, map[string]string{})
	cases := []struct {
		path   string
		wantNS bool
	}{
		{"/local/foo.go", true}, // 9sh's own top-level entry
		{"/p/x/y.go", true},     // a bind
		{"/local", true},        // the entry itself
		{"/etc/hosts", false},   // nothing by that name in the namespace
		{"/", false},            // the root is the OS root
		{"/p/../etc/x", false},  // cleaned before deciding
		{"/nosuch/file", false}, // not in the namespace: an OS path, even if missing there too
		{"/local/new/dir/x", true},
	}
	for _, c := range cases {
		if got := resolveAbs(c.path); got.ns != c.wantNS {
			t.Errorf("resolveAbs(%q) = %+v, want ns=%v", c.path, got, c.wantNS)
		}
	}
}

func TestResolveWithoutNamespace(t *testing.T) {
	t.Run("no socket", func(t *testing.T) {
		t.Setenv(nsSockEnv, "")
		if got := resolveAbs("/local/foo.go"); got.ns {
			t.Errorf("resolveAbs with no namespace = %+v, want an OS path", got)
		}
	})
	t.Run("socket set but nothing listening", func(t *testing.T) {
		t.Setenv(nsSockEnv, filepath.Join(t.TempDir(), "gone.sock"))
		if got := resolveAbs("/local/foo.go"); got.ns {
			t.Errorf("resolveAbs with an unreachable namespace = %+v, want an OS path", got)
		}
	})
}

func TestResolveFrom(t *testing.T) {
	nsTestTree(t, map[string]string{})
	nsBase := location{ns: true, path: "/p/docs/a.md"}
	osBase := location{path: "/home/me/a.md"}
	cases := []struct {
		base location
		link string
		want location
	}{
		{nsBase, "b.md", location{ns: true, path: "/p/docs/b.md"}},
		{nsBase, "../c.md", location{ns: true, path: "/p/c.md"}},
		{nsBase, "/etc/hosts", location{path: "/etc/hosts"}},
		{osBase, "b.md", location{path: "/home/me/b.md"}},
		{osBase, "/local/x.md", location{ns: true, path: "/local/x.md"}},
	}
	for _, c := range cases {
		if got := resolveFrom(c.base, c.link); got != c.want {
			t.Errorf("resolveFrom(%v, %q) = %+v, want %+v", c.base, c.link, got, c.want)
		}
	}
}

func TestLocationString(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	cases := []struct {
		loc  location
		want string
	}{
		{location{path: filepath.Join(dir, "a", "b.go")}, "a/b.go"},
		{location{path: dir}, "."},
		{location{path: "/etc/hosts"}, "/etc/hosts"},
		{location{ns: true, path: "/local/b.go"}, "/local/b.go"},
	}
	for _, c := range cases {
		if got := c.loc.String(); got != c.want {
			t.Errorf("%+v.String() = %q, want %q", c.loc, got, c.want)
		}
	}
}

func TestReadTarget(t *testing.T) {
	dir := writeTree(t, map[string]string{"src/a.go": "package a\n"})
	t.Setenv(nsSockEnv, "")
	t.Chdir(dir)

	if src, err := readTarget(resolveArg("src/a.go"), "src/a.go"); err != nil || string(src) != "package a\n" {
		t.Errorf("existing file = %q, %v", src, err)
	}
	if src, err := readTarget(resolveArg("src/new.go"), "src/new.go"); err != nil || src != nil {
		t.Errorf("new file in an existing directory = %q, %v; want an empty buffer", src, err)
	}
	for _, arg := range []string{"srcc/new.go", "srcc/"} {
		if _, err := readTarget(resolveArg(arg), arg); err == nil || !strings.Contains(err.Error(), "no such directory") {
			t.Errorf("readTarget(%q) error = %v, want \"no such directory\"", arg, err)
		}
	}
}

// TestNamespaceFileSavesThroughNamespace: a file opened by a namespace
// path is written back there, and an OS file of the same name in the
// working directory is left alone.
func TestNamespaceFileSavesThroughNamespace(t *testing.T) {
	parent := nsTestTree(t, map[string]string{"p/x.md": "# old\n"})
	elsewhere := writeTree(t, map[string]string{})
	t.Chdir(elsewhere)

	loc := resolveArg("/p/x.md")
	src, err := readTarget(loc, "/p/x.md")
	if err != nil || !loc.ns {
		t.Fatalf("readTarget(/p/x.md) = %q, %v at %+v", src, err, loc)
	}
	seg := segmenterFor(loc.path, nil)
	m := newModel(loc.String(), src, seg, seg.Segment(src), nil, nil)
	m.loc = loc
	m.setEdited(0, "# new\n")
	if msg := m.saveCmd()().(saveDoneMsg); msg.err != nil {
		t.Fatalf("save: %v", msg.err)
	}
	if got, _ := os.ReadFile(filepath.Join(parent, "p", "x.md")); string(got) != "# new\n" {
		t.Errorf("namespace file = %q, want the saved content", got)
	}
	if _, err := os.Stat(filepath.Join(elsewhere, "p")); !os.IsNotExist(err) {
		t.Error("the save also created something under the working directory")
	}
}
