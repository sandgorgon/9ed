# Path resolution review (2026-12-04)

Status: **decided and implemented.** Option A was chosen on 2026-12-05
and shipped in v0.16.0: a relative path is an OS path from the working
directory, and an absolute path goes through 9sh's namespace only when
its first element is there. See the README's "Namespace-aware file I/O"
section and `cmd/9ed/paths.go`. The rest of this document is the review
as written before the decision; its "today" describes v0.15.1.

## How 9ed handles paths today

Every filesystem operation decides independently, on every call, whether
to use 9sh's namespace or the OS. It decides by trying the namespace, and
each operation has its own rule for when to fall back to the OS:

| Operation | Namespace walk | Absolute path not found there | Relative path not found there | Namespace unreachable |
|---|---|---|---|---|
| `readFileNS` / `atomicWrite` / `removeFile` | parent dir | use the OS | error | **use the OS** |
| `pathIsDir` | full path | use the OS | "not a dir" | **use the OS** |
| `listDir` (browser) | full path | use the OS | **use the OS working dir** | **use the OS** |
| `locateLinkFile` | each ancestor | any error: try the next ancestor | same | — |

Each call also opens a new connection, so a directory check followed by a
read can be answered by two different sources.

## Root causes

1. **"A relative path means `/local`" contradicts how 9sh works.** In 9sh
   v0.21.1, `/local` is bound once to 9sh's *launch* directory
   (`cmd/9sh/main.go:200`). `cd(...)` only changes the OS directory jobs
   start in (`kyu/eval/cd.go:58`, which feeds `cmd.Dir`). So after
   `cd("sub")`, `9ed foo.go` opens `<launch>/foo.go`, not `sub/foo.go`.
   If that file is missing, you get an empty buffer and Ctrl+S creates the
   file in the wrong directory. A bare `9ed` lists the launch directory.
2. **Where a path goes depends on whether a lookup succeeded, not on a
   fixed rule.** The table shows four policies for the same path. If 9sh's
   socket goes away, a relative-path save quietly goes to the OS working
   directory, contradicting `nsopen.go`'s own doc.
3. **There's no single answer to "which file is this?"** `samePath`
   (`/goto`) uses the OS working dir even under 9sh; `findOpenBuffer`
   compares namespace paths by spelling; `linkNamesFile` uses the OS
   absolute path plus a suffix match; `advertisedPath` writes an absolute
   path outside 9sh and the path as given under it; the browser uses a
   plain `filepath.Join`. "Is it a directory?" is answered three ways
   (namespace stat, `os.Stat`, `DirEntry.IsDir`, which doesn't follow
   symlinks).

## What any fix needs

- **One file-access interface:** a `vfs` (Stat, ReadFile, ReadDir,
  WriteAtomic, Remove) with OS and namespace versions. The namespace
  version keeps one connection and reconnects when it drops. Nothing
  outside it calls `os.*`.
- **Each path resolved once:** command-line, browser, link and `/goto`
  paths become a `location{backend, absolute path}` through one function.
  No fallback after that; an unreachable namespace is a visible error.
- **One way to compare files:** discovery files, `findOpenBuffer`,
  `linkNamesFile` and `/goto` all compare `location` values.
- **One directory check:** `Stat` that follows symlinks, everywhere.

## Options for the routing rule

**A. Use the OS by default, the namespace only for namespace-only paths (recommended).**
A relative path is resolved against the process's working directory
(correct after a 9sh `cd`) to an absolute OS path. An absolute path goes
to the namespace only if its first component is one of the namespace's
top-level entries, read once at startup (`/jobs`, `/p`, `/n/...`;
`/local/...` is always a namespace path). Otherwise it goes to the OS.
- Pros: fixes the `cd` bug, behaves the same with or without 9sh, needs no
  9sh change.
- Cons: a relative path won't follow a rebind of `/local` (today `/local`
  is a plain view of the launch dir, so the bytes are the same). If a
  namespace top-level name matches a real top-level OS directory, the
  namespace wins for that path.

**B. Everything goes through the namespace.**
Under 9sh, every operation uses the namespace and never falls back to the
OS. Needs 9sh to export the current directory as a namespace path (e.g.
`$_9SH_CWD=/local/sub`), and to bind the host filesystem somewhere if
absolute OS paths should still work.
- Pros: fully consistent; every rebind is honored.
- Cons: blocked on 9sh changes (upstream spec needed); `9ed /etc/hosts`
  breaks under 9sh until the host filesystem is bound.

**C. Keep the hybrid approach, made consistent.**
One resolver with a fixed routing table instead of "try the namespace and
see". An unreachable namespace is an error. Relative paths use `/local`
only when the OS working dir is inside the launch dir (mapped to
`/local/<rel>`), otherwise the OS. Needs the launch dir exported by 9sh.
- Pros: the least behavior change.
- Cons: still two path sources and the "which one won?" questions that
  come with them; the most complex to explain.

**Recommendation:** build the shared pieces with Option A as the routing
rule. The rule lives in one function, so switching to B later means
changing that function once 9sh can report the namespace path of the
current directory.

Phases:
1. Add the `vfs`/`location` layer and move every call site to it, with
   behavior unchanged.
2. Switch the routing rule; make an unreachable namespace an error.
3. Move all path comparisons onto `location`.
4. Remove the code the new layer replaces.

## Related bugs from the same review (not yet fixed)

### Links and switching files
1. **Data loss:** a save that's still running can write the old file's
   content into the newly opened file. Ctrl+S isn't skipped on a clean
   buffer, and `saveDoneMsg` doesn't check which file it belongs to
   (`main.go:1292`, `save.go:62`). Confirmed with a probe test. Fix: tag
   `saveDoneMsg` with the path (or a counter `openFile` bumps); refuse to
   follow a link while a save is running.
2. **Scroll position carries over to the next file:** `openFile` doesn't
   reset `docTop`/`docCursor` (`links.go:439`); `goBack` has the same
   problem. Confirmed with a probe test.
3. **A hand-off can jump the wrong file:** it sends a bare line number to
   the other instance's `/goto` (`links.go:322`); fix: send `path:line`.
4. **The hand-off result acts on stale state:** `finishHandoff`
   (`links.go:381`) can replace the file after you've moved on; double
   Enter sends two hand-offs. Fix: track the pending hand-off and ignore
   stale replies.
5. **A 9P write or `/goto` can land on the wrong file:** `p9WriteMsg` /
   `p9GotoMsg` carry only an index or line (`fs9p.go:380`,
   `main.go:1144`). Fix: stamp them with the path and reject mismatches.
6. Opening the link picker reads whole files in every ancestor directory
   (and opens a new 9P connection per try) inside `Update`
   (`links.go:150`).
7. `locateLinkFile` skips past any error, not just "not found"
   (`links.go:266`).
8. `linkNamesFile` uses the OS working dir under 9sh; `~/…` links never
   match the current file (`links.go:90`).
9. `findOpenBuffer` compares namespace paths by spelling (`links.go:297`).
10. A related save bug that predates the link work: edits typed while a
    save is running are lost (`saveDoneMsg` sets `edited = nil`).

### Directory on the command line / browser
1. A symlink to a directory is listed as a file, and choosing it makes 9ed
   exit with "is a directory" (`browse.go:56`). Confirmed with a probe.
2. Choosing something that can't be opened ends the program instead of
   returning to the list (`main.go:212`).
3. A failure in the browser exits with status 0 (`browse.go:218`).
4. There's no way back up once you go into a subdirectory, though going
   back to `root` is always possible.
5. The browser and the editor can disagree about which directory a
   relative path means under 9sh (`nsopen.go:250` vs `:67`).
6. Outdated docs: `main.go:161–172` (says "plain os.Stat"), `README.md:485`
   (says `Ctrl+C`; the code uses `Ctrl+Q`), the usage string at
   `main.go:158`.
7. A directory that doesn't exist (`9ed srcc/`) opens an empty buffer and
   fails only on save.

The path-resolution rework (phases 1–3) would fix directory bugs 1 and 5
and link bugs 7–9 along the way; the rest need separate fixes.
