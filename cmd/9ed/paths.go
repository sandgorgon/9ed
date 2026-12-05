// Path resolution: every path 9ed is given — on the command line, in a
// link, picked in the directory browser, written to /goto — becomes a
// location exactly once, and every file operation and every "is this
// the same file?" question works on locations from then on. Nothing
// tries the namespace and then falls back to the OS.
//
// The rule (see resolveArg):
//
//   - A relative path is an OS path, taken from the working directory.
//     Under 9sh that is the directory 9sh's cd() put the job in, so
//     `cd("sub"); 9ed foo.go` opens sub/foo.go.
//   - An absolute path is a namespace path when its first element is
//     something 9sh's namespace has at its root (/local, /jobs, /env,
//     a bind like /p or /n/host). Anything else (/etc/hosts, /home/…)
//     is an OS path.
//
// A relative path found *inside* something — a link in a file, an
// entry in a directory listing — is taken from where it was found
// instead (see resolveFrom), so a link in /p/docs/a.md to b.md means
// /p/docs/b.md, in the namespace.

package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/sandgorgon/9ed/notes"
)

// location is where a file lives: in 9sh's namespace (ns) or on the
// OS filesystem, at an absolute, cleaned path there.
type location struct {
	ns   bool
	path string
}

// fsys is the fileSystem l lives on.
func (l location) fsys() fileSystem {
	if l.ns {
		return namespace
	}
	return osFS{}
}

// dir is l's parent directory, on the same backend.
func (l location) dir() location {
	return location{ns: l.ns, path: filepath.Dir(l.path)}
}

// join is rel taken from directory l, on the same backend.
func (l location) join(rel string) location {
	return location{ns: l.ns, path: filepath.Join(l.path, rel)}
}

// sidecar is the location of l's .9an notes file (see package notes):
// beside it, on the same backend.
func (l location) sidecar() location {
	return location{ns: l.ns, path: notes.SidecarPath(l.path)}
}

// isTop reports whether l can't go up any further: the OS root, or a
// namespace top-level entry like /local — the namespace's own root
// isn't a directory 9ed can list files from in any useful way.
func (l location) isTop() bool {
	if l.ns {
		return len(splitElems(l.path)) <= 1
	}
	return filepath.Dir(l.path) == l.path // "/", or a path with no parent at all
}

// String is how l is shown to the user: an OS path inside the working
// directory relative to it (as it would have been typed), anything
// else in full.
func (l location) String() string {
	if l.ns {
		return l.path
	}
	if cwd, err := os.Getwd(); err == nil {
		if rel, err := filepath.Rel(cwd, l.path); err == nil && rel != ".." && !strings.HasPrefix(rel, "../") {
			return rel
		}
	}
	return l.path
}

// resolveArg turns a path as typed — on the command line, or written
// to /goto — into a location (see the file comment for the rule).
func resolveArg(arg string) location {
	if arg == "" {
		arg = "."
	}
	if !filepath.IsAbs(arg) {
		if abs, err := filepath.Abs(arg); err == nil {
			return location{path: abs}
		}
		return location{path: filepath.Clean(arg)}
	}
	return resolveAbs(arg)
}

// resolveFrom turns a path found in base — a link in that file — into
// a location: an absolute path by resolveArg's rule, a relative one
// from base's directory, on base's backend.
func resolveFrom(base location, p string) location {
	if filepath.IsAbs(p) {
		return resolveAbs(p)
	}
	return base.dir().join(p)
}

// resolveAbs places an absolute path: in the namespace if its first
// element is at the namespace's root, on the OS otherwise — including
// when no namespace is reachable at all.
func resolveAbs(p string) location {
	p = filepath.Clean(p)
	elems := splitElems(p)
	if len(elems) > 0 {
		if _, err := namespace.Stat("/" + elems[0]); err == nil {
			return location{ns: true, path: p}
		}
	}
	return location{path: p}
}
