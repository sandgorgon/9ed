// Namespace-aware file I/O: when 9ed runs as a job under a 9sh that was
// started with `-listen-unix`, 9sh exports the socket path as
// $_9SH_UNIX_SOCK to every job it spawns (mirrors SSH_AUTH_SOCK's
// discovery pattern — see 9sh's cmd/9sh/main.go bootstrap and
// remote.ListenUnix). Dialing it gives 9ed the same view of a file 9sh
// itself has, instead of 9ed's own raw OS calls, which would silently
// bypass any rebind the user has set up.
//
// Resolution never consults the OS working directory. cwd is a
// convenience for a plain local-filesystem program's relative paths;
// a 9sh native program is dispatched through the namespace, which has
// its own root, so leaning on cwd here would silently reintroduce a
// second, inconsistent notion of "relative to what." Instead:
//
//   - An absolute argv path is tried as a literal namespace path first
//     (split on "/", walked from the namespace root as given). If that
//     doesn't resolve, the namespace doesn't claim it, and it's opened
//     as a real absolute OS path instead.
//   - A non-absolute argv path is always rooted at /local, 9sh's own
//     bind for the job's working directory (see cmd/9sh/main.go's
//     bootstrap) — never the process's actual OS cwd. If that doesn't
//     resolve, there's no cwd fallback to fall to (see above), so it's
//     a hard failure.
//
// Either way, once the parent directory of the target resolves in the
// namespace but the final component doesn't, that's not a failure —
// it means the location is real but the file itself doesn't exist yet,
// which readFileNS reports as a wrapped fs.ErrNotExist so callers that
// already special-case "no such file, start a new buffer" don't need a
// second code path for the namespace case.
//
// 9sh does *not* project its namespace onto the OS filesystem for
// spawned children (it's a purely in-process 9P construct, package ns),
// so this dial is the only way in; there's no ambient inheritance to
// rely on just because 9ed happens to have been launched from within a
// 9sh session.

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// nsSockEnv names the environment variable 9sh exports when started
// with -listen-unix. See 9sh's cmd/9sh/main.go bootstrap.
const nsSockEnv = "_9SH_UNIX_SOCK"

// readFileNS reads path, preferring 9sh's namespace (see nsReadFile)
// when one is reachable and falling back to plain os.ReadFile otherwise
// — the shared best-effort read both the source file and its .9an
// sidecar (see notes.SidecarPath) go through, so a sidecar honors the
// same /local rebind a source read does. A path the namespace claims
// but that doesn't (yet) exist there comes back as a wrapped
// fs.ErrNotExist, exactly like os.ReadFile's own not-exist error, so a
// caller that treats "file doesn't exist" as "start a new buffer"
// doesn't need to special-case which source the error came from.
func readFileNS(path string) ([]byte, error) {
	if data, found, err := nsReadFile(path); found {
		return data, err
	}
	return os.ReadFile(path)
}

// splitElems splits an argv path into the sequence of names to Walk
// from wherever the caller starts (the namespace root for an absolute
// path, /local for a relative one — see nsReadFile/nsSaveFile/
// nsListDir), after normalizing it with filepath.Clean so "./foo" and
// "foo" resolve identically. A path that cleans down to "/" or "."
// yields nil: the starting point itself, not a name under it.
func splitElems(path string) []string {
	clean := filepath.ToSlash(filepath.Clean(path))
	trimmed := strings.Trim(clean, "/")
	if trimmed == "" || trimmed == "." {
		return nil
	}
	return strings.Split(trimmed, "/")
}

// nsPathElems resolves path to the full sequence of names to Walk from
// the namespace root: path's own elements when absolute, or /local's
// when not (see the package doc comment for why cwd never enters into
// this).
func nsPathElems(path string) []string {
	if filepath.IsAbs(path) {
		return splitElems(path)
	}
	return append([]string{"local"}, splitElems(path)...)
}

// nsClaim decides, by today's try-the-namespace-first rules, whether
// the namespace answers for a file at path: it does if a namespace is
// reachable and the file's parent directory resolves there. An
// absolute path whose parent doesn't resolve isn't the namespace's
// (found=false: use the OS). A relative path's parent is under /local,
// so one that doesn't resolve is an error (found=true, err set) rather
// than a fallback to the OS working directory. nsPath is the absolute
// namespace path to hand to nsFS.
func nsClaim(path string) (nsPath string, found bool, err error) {
	if !namespace.available() {
		return "", false, nil
	}
	elems := nsPathElems(path)
	if len(elems) == 0 {
		return "", false, nil // the root or /local itself, not a file
	}
	nsPath = "/" + strings.Join(elems, "/")
	parent := "/" + strings.Join(elems[:len(elems)-1], "/")
	if _, statErr := namespace.Stat(parent); statErr != nil {
		if filepath.IsAbs(path) {
			return "", false, nil // not a namespace path; try the real fs
		}
		return "", true, fmt.Errorf("nsopen: %s: %w", path, statErr)
	}
	return nsPath, true, nil
}

// nsReadFile reads path through 9sh's namespace when the namespace
// claims it (see nsClaim). found=false means the caller must use
// os.ReadFile instead. With found=true, err distinguishes a successful
// read, "the directory is real but this file doesn't exist there yet"
// (err wraps fs.ErrNotExist), and a real failure.
func nsReadFile(path string) (data []byte, found bool, err error) {
	nsPath, found, err := nsClaim(path)
	if !found || err != nil {
		return nil, found, err
	}
	data, err = namespace.ReadFile(nsPath)
	return data, true, err
}

// nsIsDir reports whether path names a directory in 9sh's namespace.
// found=false means the namespace has nothing to say (none reachable,
// or an absolute path it doesn't claim) and the caller should ask the
// OS; found=true means isDir is the namespace's answer — false for a
// relative path that doesn't exist there, which is "not a directory",
// not an error.
func nsIsDir(path string) (isDir, found bool) {
	if !namespace.available() {
		return false, false
	}
	elems := nsPathElems(path)
	if len(elems) == 0 {
		return false, false // the namespace root itself: let the OS answer
	}
	info, err := namespace.Stat("/" + strings.Join(elems, "/"))
	if err != nil {
		return false, !filepath.IsAbs(path)
	}
	return info.isDir, true
}

// pathIsDir reports whether path is a directory, asking 9sh's namespace
// first (see nsIsDir) and the OS otherwise — the namespace-aware
// counterpart of an os.Stat(...).IsDir() check, which can't see a path
// that exists only as a namespace bind (e.g. /p).
func pathIsDir(path string) bool {
	if isDir, found := nsIsDir(path); found {
		return isDir
	}
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

// nsListDir lists path's entries through 9sh's namespace. Unlike
// nsReadFile, any failure falls back to the OS listing (ok=false),
// relative path or not: browsing is exploratory, so degrading to the OS
// view (see browse.go's listDir) is more useful than an error.
func nsListDir(path string) (entries []dirEntry, ok bool) {
	if !namespace.available() {
		return nil, false
	}
	entries, err := namespace.ReadDir("/" + strings.Join(nsPathElems(path), "/"))
	return entries, err == nil
}

// nsSaveFile writes data to path through 9sh's namespace (see
// nsFS.WriteFile) when the namespace claims it (see nsClaim).
// found=false means "use atomicWriteOS"; found=true commits to err,
// including a relative path whose directory doesn't resolve, which is
// a failure to report rather than retry against the real filesystem.
func nsSaveFile(path string, data []byte) (found bool, err error) {
	nsPath, found, err := nsClaim(path)
	if !found || err != nil {
		return found, err
	}
	return true, namespace.WriteFile(nsPath, data)
}

// nsRemoveFile deletes path through 9sh's namespace, with nsSaveFile's
// found/err contract. A file that doesn't exist is not an error.
func nsRemoveFile(path string) (found bool, err error) {
	nsPath, found, err := nsClaim(path)
	if !found || err != nil {
		return found, err
	}
	return true, namespace.Remove(nsPath)
}
