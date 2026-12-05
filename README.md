# 9ed

[![CI](https://github.com/sandgorgon/9ed/actions/workflows/ci.yml/badge.svg?branch=master)](https://github.com/sandgorgon/9ed/actions/workflows/ci.yml?query=branch%3Amaster)

A segmented/card TUI text editor: two modes (Nav/Edit) over a file decomposed
into structurally meaningful **cards** — a Go func, a Markdown heading, a
[`kyu`](https://github.com/sandgorgon/9sh) top-level statement, and so on.
Built entirely on stdlib plus three sibling Plan-9-flavored Go modules —
[`tui`](https://github.com/sandgorgon/tui),
[`9p`](https://github.com/sandgorgon/9p),
[`9sh`](https://github.com/sandgorgon/9sh) — no other dependencies. Two more
modules in the same family, [`9vcs`](https://github.com/sandgorgon/9vcs) and
[`9auth`](https://github.com/sandgorgon/9auth), are deliberately *not*
dependencies — see [Why no `9auth`](#why-no-9auth) below.

Status (`v0.16.0`): M0–M12 implemented —
deck segmentation for Markdown, Go, Bash, C/C++, Haskell, `kyu`,
Python, Rust, JavaScript/TypeScript, YAML and TOML (plus a plain-text
fallback for anything else),
Nav/Edit mode shell with `o`/`O` card insertion, `gg`/`G`/`PgUp`/`PgDn`/
cross-card-jump navigation (restoring each card's cursor position across
a jump), full-text smart-case search across titles and bodies with regexp,
jump-to-match/`Ctrl+N`/`Ctrl+P` walking, match highlighting, and
whole-file confirm-replace (see [Search and
replace](#search-and-replace) below), directory browsing for bare
`9ed`/`9ed <dir>` invocation (see [Directory
browsing](#directory-browsing) below), Acme-style `path:line` plumbing
(see [Plumbing](#plumbing) below), a cross-instance buffer picker (`b`, see [Cross-instance buffer
picker](#cross-instance-buffer-picker) below), a per-card revert for
unsaved body edits (`u`, see [Reverting unsaved
edits](#reverting-unsaved-edits) below), cut/copy/paste at both the
card and text-selection level with a quit confirmation for unsaved
changes (see [Cut, copy, and paste](#cut-copy-and-paste) below),
precise go-to-line, line numbers
in a themed gutter, syntax highlighting for every language it segments (see
[Syntax highlighting](#syntax-highlighting) below), mouse click/scroll in Nav
mode (see [Mouse support](#mouse-support) below), atomic save, a runtime
light/dark theme toggle (`t`), soft line wrap in Edit mode (`w`/`Ctrl+W`,
see [Line wrapping](#line-wrapping) below), a 9P server
surface for a running buffer with `/body`, writable card bodies, `/goto` and a
`/ctl` to save and reload (see [Scripting a buffer](#scripting-a-buffer)),
namespace-aware open/save (relative paths from the working
directory, absolute ones through 9sh's namespace when it has them) with
support for opening a nonexistent path to create a new file (see
[Namespace-aware file I/O](#namespace-aware-file-io) below), card
annotations — markdown notes plus `todo`/`needs-review` badges, with
orphaned notes listed for reattaching (see
[Card annotations](#card-annotations) below), and link following that
also jumps to the cards that mention the current one (see
[Following links](#following-links) below). `9auth` is deliberately
not integrated directly; see [`upstream-specs/`](upstream-specs/) for
gaps this project has filed against its own dependencies along the
way.

## Install

Grab a prebuilt binary from the
[Releases page](https://github.com/sandgorgon/9ed/releases) — each
release has `.tar.gz`s for `linux/amd64`, `linux/arm64`,
`darwin/arm64`, and `darwin/amd64`, plus a `.sha256` to verify against:

```
curl -LO https://github.com/sandgorgon/9ed/releases/download/<tag>/9ed_<tag>_linux_amd64.tar.gz
tar xzf 9ed_<tag>_linux_amd64.tar.gz
```

That unpacks a directory with the `9ed` binary, `LICENSE`, and this
`README.md`. Put the binary somewhere on your `PATH`.

Or build from source:

```
git clone https://github.com/sandgorgon/9ed.git && cd 9ed
go build -o 9ed ./cmd/9ed
```

## Quick start

```
9ed main.go
```

opens `main.go` decomposed into **cards** — a Go func, a Markdown
heading, a `kyu` top-level statement, and so on, depending on the
file's language. You land in **Nav mode**, which shows the whole file
card by card: each card's full text under a one-line header naming its
kind and title. This is the view you spend most of your time in —
think of it as one level up from a plain text editor, where you move
between meaningful chunks of the file instead of individual lines.

- `j`/`k` (or the arrow keys) move to the next/previous card, bringing
  its header to the top of the screen.
- `PgUp`/`PgDn` and the mouse wheel scroll instead — how you read a
  card taller than the screen. The current card is whichever one is at
  the top, and its header stays pinned there while you're partway
  through it; `k` from there goes back to that card's start first.
- `v` switches to the **outline**: just the cards' headers, one row
  each, for an overview of a long file. `v` again switches back.
- `gg` jumps to the first card, `G` to the last; typing digits first
  (e.g. `12G`) jumps to line 12 directly, not card 12 — handy for
  landing exactly where a compiler error or `grep` match points.
- `Enter` opens the highlighted card in **Edit mode** — a real text
  editor, scoped to just that card's body. Type normally; `Esc` goes
  back to Nav (not `Ctrl+C` — see [Cut, copy, and
  paste](#cut-copy-and-paste) below for why).
- `Ctrl+S` saves, from either mode. If another program changed the
  file since 9ed read it, nothing is written and the status line says
  so: `Ctrl+S` again overwrites their change, `Ctrl+L` reloads the
  file (dropping your edits).
- `Ctrl+Q` quits. With unsaved changes, it asks first — `s`: save and
  quit, `q`/`y`: quit without saving, `esc`/`n`: cancel — a clean
  buffer quits instantly, no prompt.
- `?` opens the full keybindings screen any time — the same reference
  as [Keybindings](#keybindings) below, always in sync since both come
  from the same place in the code. `?`, `q`, or `Esc` closes it.

Nothing here is destructive to try: `o`/`O` (insert a new card below/
above the highlighted one) and everything else Nav mode's own key
table below lists are all easy to undo with `u` (revert) before you
ever save.

Beyond a single file, `9ed dir/` (or bare `9ed`, which uses the current
directory) opens a directory browser instead — see [Directory
browsing](#directory-browsing). `9ed main.go:42` opens a file and jumps
straight to that line — see [Plumbing](#plumbing).

## Keybindings

The same reference is always one `?` away inside 9ed itself, so this
table never has to be memorized — it's here for browsing before you've
even installed it, or searching this page.

**Global (either mode):**

| Key | Action |
|---|---|
| `Ctrl+S` | Save |
| `Ctrl+L` | Reload the file from disk |
| `Ctrl+Q` | Quit (asks first if there are unsaved changes) |

**Nav mode:**

| Key | Action |
|---|---|
| `j`/`k`, `↑`/`↓` | Previous / next card |
| `gg` / `G` | First / last card |
| `{n}G` | Go to line `n` |
| `PgUp`/`PgDn` | Scroll a page (outline: move a page of cards) |
| `v` | Switch between the document and outline views |
| `Enter` | Edit the highlighted card |
| `o` / `O` | Insert a new card below / above |
| `n` | Edit the card's note |
| `N` | List orphaned notes (see [Card annotations](#card-annotations)) |
| `f` | Toggle its `todo` flag |
| `r` | Toggle its `needs-review` flag |
| `u` | Revert unsaved edits to this card |
| `y` | Copy card |
| `x` | Cut card |
| `p` / `P` | Paste card below / above |
| `/` | Search |
| `b` | Open the buffer picker |
| `l` | List the card's links and the cards that mention it; `Enter` jumps |
| `Ctrl+O` | Back to where a link was followed from |
| `t` | Toggle light/dark theme |
| `w` | Toggle line wrap in Edit mode (see [Line wrapping](#line-wrapping)) |
| `q` | Quit |
| `?` | Toggle this help screen |

**Edit mode** (editing one card's body):

| Key | Action |
|---|---|
| `Esc` | Back to Nav |
| `Ctrl+↑` / `Ctrl+↓` | Jump to the previous / next card, staying in Edit mode |
| `Ctrl+N` / `Ctrl+P` | Next / previous search match |
| `Ctrl+O` | Back to where a link was followed from |
| `Ctrl+W` | Toggle line wrap (see [Line wrapping](#line-wrapping)) |
| `Ctrl+C` / `Ctrl+X` / `Ctrl+V` | Copy / cut / paste the selection |
| `Ctrl+S` | Save |

**Search** (`/` from Nav):

| Key | Action |
|---|---|
| type | Filter by title, or a regexp pattern |
| `Ctrl+R` | Switch between the pattern field and a replacement field |
| `Enter` | Jump to the match, or start a confirm-replace walk if a replacement is set |
| `Esc` | Cancel |

**Replace** (mid confirm-replace walk):

| Key | Action |
|---|---|
| `y` | Replace this match |
| `n` | Skip it |
| `a` | Replace all remaining matches, no more asking |
| `q` / `Esc` | Stop |

**Note editing** (`n` from Nav):

| Key | Action |
|---|---|
| `Esc` | Back to Nav |
| `Ctrl+S` | Save |

**Link picker** (`l` from Nav):

| Key | Action |
|---|---|
| `j`/`k`, `↑`/`↓` | Move |
| `Enter` | Follow the link (opens another file in place if needed), or jump to a card that mentions this one |
| `q` | Back |

The status line shows what `Enter` will do for the selected link. The
`?` help screen has a "LINK FORMS" reference of what counts as a link;
see also [Following links](#following-links).

**Orphaned notes** (`N` from Nav):

| Key | Action |
|---|---|
| `j`/`k`, `↑`/`↓` | Move |
| `Enter` | Attach the note to the current card |
| `d` | Delete the note |
| `q` | Back |

**Buffer picker** (`b` from Nav):

| Key | Action |
|---|---|
| `j`/`k`, `↑`/`↓` | Move |
| `Enter` | Inspect the selected buffer |
| `Esc` / `q` | Back |

**Buffer inspect:**

| Key | Action |
|---|---|
| `Enter` | Jump to the typed line in that buffer |
| `Esc` | Back |

See [Cross-instance buffer picker](#cross-instance-buffer-picker) for
what the buffer picker/inspect views are actually for.

## What this is

- On disk, a file 9ed edits is always plain text — 9ed never invents a
  format of its own. The **deck** (a file's cards) is a view computed by a
  `Segmenter`, recomputed from the bytes, never stored.
- Every running buffer serves its own state over 9P
  (`github.com/sandgorgon/9p/server`) — `/cards/<n>/{title,body,lang}`,
  `/tag`, `/body`, `/ctl` — so scripting a buffer (from `kyu`, or any shell) is a matter of
  reading and writing files, not calling into an editor-specific API.
- Languages: Markdown, Go, Bash, C/C++, Haskell, `kyu`, Python, Rust,
  JavaScript/TypeScript, YAML, and TOML. Go and `kyu` get real AST-based
  segmentation (`go/parser`/`go/ast` for Go, `9sh/kyu/parser` for `kyu`);
  the others use good-enough structural heuristics rather than a full
  parser. Python, Rust, JS/TS, YAML and TOML share one line-based
  segmenter: a card starts at a top-level item in column 0 (a `def` or
  `class`, an `fn`/`struct`/`impl`, a `function`/`class`/`const`, a
  top-level YAML key or list item, a TOML `[table]`), and takes the
  comments, decorators and attributes directly above it along. Runs of
  imports, and of other top-level statements, are one card. Multi-line
  strings, block comments and template literals are tracked, so an
  item-like line inside one doesn't start a card.

## Syntax highlighting

Edit mode highlights every language `segmenterFor` knows. Go and
`kyu` — the two with their own real tokenizer already available (Go via
stdlib `go/scanner`, `kyu` via `9sh`'s own `kyu/lexer`) — get exact,
token-accurate highlighting. The others use a
combined regexp per language instead — a "good enough heuristic," not a
real grammar, the same trade-off `CSegmenter`/`BashSegmenter`/
`HaskellSegmenter` already accept for structural segmentation.

Go and the other code languages share up to eight semantic roles, each in a
fixed theme color: keyword, comment, string/char literal, numeric
literal, type name, constant, and — where the language has one —
builtin function/command, preprocessor directive (also used for
decorators, Rust attributes and YAML document markers), pragma, or
variable (shell variables, YAML anchors). YAML keys and TOML keys are
colored as types, TOML table headers as keywords. `kyu` uses keyword/comment/string/number/constant (its
`true`/`false`/`null` are colored as constants, not keywords), plus a
Path literal styled like a string; its lexer has no separate
builtin-function token kind, so that role doesn't apply. Markdown's
inline constructs don't fit that scheme, so it gets its own ten
categories: heading, bold, italic, strikethrough, inline/fenced code,
link, image, blockquote, list marker, and horizontal rule — each styled
distinctly (a link/image is underlined; bold/italic/strikethrough add
only an attribute, leaving color alone).

## Line wrapping

In Edit mode, a line wider than the screen is either **wrapped** onto
the following rows at word boundaries, or left on one row that
**scrolls sideways** as the cursor moves along it. Wrapping is on by
default for Markdown and plain-text files and off for code and config
files, where a wrapped line reads like two statements.
Nav mode's document view follows the same setting. `w` in Nav mode or
`Ctrl+W` in Edit mode toggles it for the rest of the session; opening another file through a link goes back to that
file type's default. Card notes always wrap.

Wrapping only changes how a line is shown — the file itself never
gains line breaks. While wrapped, `↑`/`↓` and `PgUp`/`PgDn` move by
screen row, `Home`/`End` still go to the start/end of the whole line,
and the line-number gutter shows each line's number on its first row
only.

Card headers — and the outline's rows — never wrap: a long title is
shortened (`…`) so its badges stay visible, and the current card's full
title is shown on the status line.

## Namespace-aware file I/O

Outside `9sh` — or under a `9sh` that wasn't started with `-listen-unix` —
9ed reads and writes files exactly like any normal editor: plain OS calls,
nothing namespace-specific happens.

`9sh` doesn't project its namespace onto the OS filesystem for spawned
children (it's a purely in-process 9P construct), so there's no ambient way
for a child process to see it. The one door in: when `9sh` is started with
`9sh -listen-unix <path>`, it exports that socket to every job it spawns as
`$_9SH_UNIX_SOCK` (mirroring `SSH_AUTH_SOCK`'s discovery pattern). 9ed
keeps one connection to it, and decides once per path where that path
lives:

- A **relative** path (`9ed foo.go`) is a file on disk, relative to the
  working directory. Under `9sh` that's the directory `cd()` put you
  in, so `cd("sub")` then `9ed foo.go` opens `sub/foo.go`.
- An **absolute** path is a namespace path when its first element is
  something at the namespace's root: `9sh`'s own `/local`, `/jobs`,
  `/env`, …, or a bind of yours like `/p` or `/n/host`. `9ed /p/x.go`
  reads and saves through the namespace, so it sees whatever `/p` is
  bound to. Anything else (`9ed /etc/hosts`) is a file on disk.

Once decided, that's where the file is read from and saved to — there
is no falling back to the other one. If you bind something over a name
that also exists on disk (say, `/tmp`), the namespace wins for paths
under it. A relative path doesn't go through `/local`, so a rebind of
`/local` applies to `9ed /local/foo.go`, not to `9ed foo.go`.

If `$_9SH_UNIX_SOCK` is set but nothing answers on it, 9ed says so on
the status line and treats every path as a file on disk. Saving through
the namespace uses the same crash-safe temp-file-then-rename as saving
to disk, carried over 9P (`cmd/9ed/fsys.go`).

A path that doesn't exist yet — namespace or disk — isn't an error, as
long as its directory exists: `9ed newfile.go` opens an empty buffer,
and the first Save creates the file for real. A directory that doesn't
exist (`9ed srcc/new.go`, `9ed srcc/`) is reported right away.

## Card annotations

Cards can carry two kinds of annotation, stored in a per-file sidecar
next to the source (`foo.go` → `foo.go.9an`) rather than inside the
source itself:

- **A markdown note** — press `n` from Nav mode to open the current
  card's note full-screen (Esc returns to Nav), the same shape as
  editing the card's own body.
- **Two fixed badges**, `todo` and `needs-review` — press `f`/`r` from
  Nav mode to toggle them directly, no picker UI.

Nav mode's card headers also show two badges 9ed computes on its own:
`✎` when a card has a note, and `↩ N` when N other cards mention that
card's name — a lexical, not semantic, cross-reference scan (only
`GoSegmenter` has a real parser; the others use structural heuristics),
so it's a hint, not a guarantee. Each row also tints by its most
prominent badge (`needs-review`, then `todo`, then a reference, then a
note) so a flagged or annotated card stands out from a plain one at a
glance, not just by its glyph. `l` lists the cards behind a `↩ N`
after the card's own links (see [Following links](#following-links)),
so you can jump to each one and `Ctrl+O` back.

The `.9an` sidecar is itself plain markdown — a `# kind: title` heading
per annotated card, an optional `flags: ...` line, then the note body —
readable and diffable on its own, and meant to be committed alongside
the source, not personal scratch. When several cards share a kind and
title (two `func init()`, say), the second one's heading reads
`# func#2: func init() {`, the third's `#3`, and so on, so each keeps
its own note. Ctrl+S writes it alongside the source, but only once
something in it has actually changed.

Renaming a card, or adding an earlier card with the same title, leaves
its note keyed to a card that's no longer there. The sidecar keeps such
an **orphaned note**, and Nav's status line counts them ("2 orphaned
notes (N)"). `N` lists them with their text: `Enter` attaches the
selected one, flags and all, to the current card (refused if that card
already has a note or flags of its own), and `d` deletes it. Either is
an unsaved change until Ctrl+S.

## Following links

`l` from Nav mode lists the links in the current card — including
unsaved edits — and `Enter` follows the selected one. What counts:

- `path.ext:LINE`, `path.ext#anchor`, Markdown `[text](target)`, and
  `http(s)://` URLs, found in **comments** for every language 9ed
  knows except Markdown, and anywhere in the text of Markdown and
  unrecognized files. Strings and code are never scanned.
- A bare symbol only after an explicit marker: `@see Name` or
  `ref: Name` (also `@see file.go:Name`, `@see #heading`). A plain word
  in a comment is never a link.

A *bare* `path.ext:LINE` or `path.ext#anchor` is only listed if that
file actually exists (so `example.com:443` isn't mistaken for a file).
Markdown links and `@see`/`ref:` targets are always listed, so a broken
one shows up as broken.

An anchor is matched against card names (exactly, then as a
Markdown-style slug: `install-guide` finds "Install Guide"). A
`path:line` that names the open file jumps to that line.

A link to **another file** is opened one of two ways. If another 9ed
instance already has that file open, the link is **handed off** to it —
its cursor jumps (via its `/goto`, like the buffer picker's plumb), and
this instance stays exactly where it is, unsaved edits and all. If the
file isn't open anywhere (or that instance can't be reached), it's
opened *in place*: 9ed is one process per buffer, so following it
replaces this instance's file rather than starting another. A relative path is tried against the
open file's directory and then each ancestor directory, nearest first
(so a repo-root-relative `deck/golang.go:27` works from anywhere
below the root). The link can land on a line (`file:42`), a card
(`file:Name`, `file#heading`), or the first card.

After the card's own links, the picker lists the cards that mention
this one — the cards behind its `↩ N` badge, counted from the text as
it is now, unsaved edits included. `Enter` jumps to one.

Every jump from the picker, within the file or to another, pushes the
file and card you left onto a back-stack, and `Ctrl+O` pops it: within
the same file it just moves back, and to another file it reopens it
(which needs saved changes, like following).

A file in 9sh's namespace is only handed off to an instance started
under the **same** namespace (its discovery file records that
namespace's `$_9SH_UNIX_SOCK`) — `/p` is a bind that another session
may resolve differently. A file on disk is the same file for every
instance, so it's handed off whichever session each runs in. The
hand-off names the file as well as the line, so an instance that has
since moved to another file refuses it, and the link opens here
instead. A second `Enter` while a hand-off is under way does nothing,
and if you leave the picker before the other instance answers, a
failed hand-off is only reported, not followed here. A link's path is placed the same way a
command-line path is (see [Namespace-aware file
I/O](#namespace-aware-file-io)), except that a relative one is taken
from the file it's in: a link in `/p/docs/a.md` to `b.md` means
`/p/docs/b.md`, in the namespace. The ancestor walk stays on that
file's side too, and in the namespace stops at the top-level entry
(`/p`). A path that names a directory is never opened as a file: link
resolution skips it, and `9ed /p/cmd` goes to the directory browser. A
link whose file exists but can't be read reports why, rather than
"not found".

Opening in place — and going back — is refused while there are unsaved
changes (`Ctrl+S` first, then follow): there's one buffer, so nowhere to
keep them. A hand-off replaces nothing, so it isn't. A missing file, or an anchor that isn't in the target file,
is reported and leaves the current file untouched. External URLs are
listed but not opened.

## Cross-instance buffer picker

9ed treats a buffer as a running process, not a slot inside one process
juggling several files — "two 9ed instances on the same file are two
distinct buffers." `b` from Nav mode lists every *other* 9ed buffer
currently running for you (reading a shared per-user runtime directory
each instance writes a small discovery file into — no 9sh involved,
works identically standalone), dialing that buffer's own 9P socket to
show its live state once selected. From there, typing a line number and
pressing Enter writes it to that buffer's `/goto`, jumping its cursor
remotely — fire-and-forget, since the result only appears in that other
process's own terminal, a different process entirely. `q` leaves the
picker; `Esc` steps back to the list from an inspected buffer.

## Reverting unsaved edits

`u` from Nav mode discards the current card's unsaved body edits,
restoring it to how it looked before this session touched it — the
per-card counterpart to `TextArea`'s own undo/redo, which is scoped to
one mounted widget instance and lost the moment you leave a card. One
step back only, no redo, and it resets on Save just like the underlying
edit itself: it's a session convenience, not version history, which is
deliberately left to `9vcs` rather than improvised here. Scoped to
body content only; a note or badge is untouched.

## Cut, copy, and paste

One internal register, shared by two granularities: Nav mode's
whole-card `y` (copy) / `x` (cut) / `p`/`P` (paste below/above,
mirroring `o`/`O`), and Edit mode's text-selection `Ctrl+C`/`Ctrl+X`/
`Ctrl+V`. Copying a card and pasting it into a selection (or the
reverse) round-trips through the same slot, the way vim's default
register serves both yank/delete and put regardless of what produced
it. Copies/cuts also best-effort mirror to the system clipboard via an
OSC 52 write — paste always reads back from the internal register
rather than the clipboard, since OSC 52's read direction is disabled
by default in most terminals for security.

This is also why quit moved from `Ctrl+C` to `Ctrl+Q`: freeing
`Ctrl+C` is what lets Edit mode use the standard copy/cut/paste trio
instead of some non-standard alternative. `q` still quits from Nav
mode as before. Quitting with unsaved card bodies or notes now asks
first (`s`: save & quit, `q`: quit without saving, `esc`: cancel)
rather than discarding them silently; a clean buffer still quits
instantly.

Known limitation: Edit mode's selection cut/paste can't apply their
edit to the live `TextArea` the way a real keystroke would — `tui` has
no way for a host app to push an edit into an already-mounted widget
while preserving its internal undo/redo — so they remount the card
instead, which resets that card's own `Ctrl+Z`/`Ctrl+Y` undo history.
Nav mode's `u` (see above) still recovers from this, just not as a
single fine-grained undo step.

## Mouse support

Nav mode also accepts a left click to select and open a card — the
mouse equivalent of moving the cursor there with `j`/`k` then pressing
`Enter` — and the wheel to scroll: three rows per tick in the document
view, one card per tick in the outline. 9ed enables SGR mouse reporting
around its own `tui.App.Run` for this, since `tui` leaves that off by
default (not every app wants click-to-focus). In Edit mode, a click
places the cursor and a drag selects text (`tui`'s own `TextArea`
handling), on wrapped rows too. The directory browser and buffer picker
stay keyboard-only for now.

## Window title

9ed sets your terminal's window title, which is what a terminal tab or
a [9mux](https://github.com/sandgorgon/9mux) pane shows: `9ed: main.go`
while editing, `9ed: main.go [unsaved]` once there are unsaved changes
(the same mark as the status line), and `9ed: browsing <dir>/` in the
directory browser. Following a link to another file retitles too. When
9ed exits, the terminal's previous title comes back (on terminals that
keep a title stack, which most xterm-compatible ones do).

## Plumbing

`9ed foo.go:42` opens `foo.go` and jumps straight to line 42 — the
`path:line` convention compilers and `grep` already use for their own
output, so pasting a build error's position as the argument just works.

A running 9ed can also be plumbed into from outside: its 9P surface
(see [Scripting a buffer](#scripting-a-buffer)) exposes a writable
`/goto`. Writing a bare line number
("`42`") jumps within whatever file is already open; writing
`path:42` additionally checks that `path` names that same file. 9ed is
still single-buffer, so it can never switch files — a mismatched path
is rejected with a clear error rather than silently ignored, so a
caller (a build script, another namespace client) can tell "jumped"
from "rejected." `path` is placed by the same rule as a command-line
path (see [Namespace-aware file I/O](#namespace-aware-file-io)), and a
relative one is taken from the receiving 9ed's working directory, so
an absolute path is the reliable form. A write to `/cards/<n>/body` or
`/goto` that lands after the buffer has switched files (a link
followed, `Ctrl+O`) is rejected too, rather than applied to the new
file.

## Scripting a buffer

Each running 9ed serves its buffer over 9P on a Unix socket,
`$XDG_RUNTIME_DIR/9ed/<pid>.sock` (or `/tmp/9ed-<uid>/<pid>.sock`
without `XDG_RUNTIME_DIR`; see
[Cross-instance buffer picker](#cross-instance-buffer-picker) for how
instances find each other):

| File | |
|---|---|
| `/tag` | the file, card count, and `unsaved` if it has unsaved edits |
| `/body` | the whole file as a save would write it now, unsaved edits included |
| `/cards/<n>/title`, `/lang` | card `n`'s title and kind |
| `/cards/<n>/body` | card `n`'s text; writing it replaces the card's text (an unsaved edit) |
| `/goto` | write `42` or `path:42` to jump (see [Plumbing](#plumbing)) |
| `/ctl` | write a command: `save`, `save!`, `reload` or `reload!` |

`/ctl` commands do what the keys do. `save` is `Ctrl+S`: it's refused
if the file changed on disk since 9ed read it, and `save!` overwrites
it anyway. `reload` reads the file from disk again and is refused
while the buffer has unsaved edits; `reload!` drops them. Closing
`/ctl`, `/goto` or a card body after writing blocks until 9ed has
done it, and the close fails with the reason if it couldn't — so a
script that edits a card body and then writes `save` knows the file is
on disk when the second close returns.

## Directory browsing

Bare `9ed`, or `9ed <dir>`, opens a directory browser instead of
requiring an exact file path — "files are cards of a directory," one
level up from 9ed's per-file card model. `j`/`k` move, `Enter` goes
into a directory or opens a file (loading it into the normal editor),
`Backspace` (or `h`, `←`) goes up a level, and `q`/`Ctrl+Q` quits
without opening anything. A symlink to a directory is listed, and
opened, as a directory. A file that can't be opened shows the error on
the status line and leaves you in the list.

A directory is listed from wherever its path lives (see
[Namespace-aware file I/O](#namespace-aware-file-io)): `9ed /p` lists
the namespace's `/p`, `9ed .` the real working directory. Going up
stops at `/` on disk, and at a top-level entry like `/local` or `/p`
in the namespace.

## Search and replace

`/` from Nav mode searches both a card's title and its body — a plain
query behaves like a substring search, but it's actually a regexp, so
real patterns work too. It ignores case unless the query has an
uppercase letter of its own ("smart case"): `walrus` finds `Walrus`,
but `Walrus` only finds `Walrus`. A letter in an escape like `\S` or
`\p{Lu}` doesn't count. Matching cards are
listed live as you type; `Enter` opens the current one in Edit mode,
landing the cursor on its first body match (not the default end-of-body
position) and highlighting every match in the card. `Ctrl+N`/`Ctrl+P`
then walk forward/backward through every occurrence in the file,
wrapping around at the ends.

`Ctrl+R` while searching switches typing to a second field for
replacement text (not `Tab` — `tui`'s focus-move claims that key before
it ever reaches 9ed). With a replacement typed, `Enter` starts a
whole-file confirm-replace walk instead of a plain jump: one match at a
time, `y` replaces it, `n` skips it, `a` replaces it and every remaining
match without asking again, `q`/`Esc` stops early — Vim's `:s///gc`
convention, chosen since a replace can't be undone once you leave a card
(undo is per-card and doesn't survive a jump).

## Why no `9auth`

9ed's own 9P server (`cmd/9ed/namespace.go`) is deliberately
Unix-domain-socket-only: a locally-run 9P server has no reason to open a
TCP port, and the socket's own file permissions (`0600`) are already the
right trust boundary — the same category a local directory sits in. Making
a running 9ed buffer reachable from another machine is `9sh`'s job, not
9ed's: `9sh` already has a complete `dial`/`bind`/`-listen` TLS+`9auth`
"network gateway" pattern that re-exports its whole namespace — anything
bound into it, a 9ed buffer included — with zero changes needed in 9ed
itself. See
[`upstream-specs/9sh-bind-local-unix-socket-9p-server.md`](upstream-specs/9sh-bind-local-unix-socket-9p-server.md)
for the (now-resolved, as of `9sh` v0.3.1) gap this uncovered.

## Dependencies

| Module | Version |
|---|---|
| `github.com/sandgorgon/9p` | v0.10.0 |
| `github.com/sandgorgon/9sh` | v0.16.2 |
| `github.com/sandgorgon/tui` | v0.14.2 |

`9vcs` and `9auth` are siblings in the same Plan-9-flavored family but are
not 9ed dependencies — see [Why no `9auth`](#why-no-9auth) above.

## License

MIT — see [`LICENSE`](LICENSE).
