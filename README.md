# 9ed

[![CI](https://github.com/sandgorgon/9ed/actions/workflows/ci.yml/badge.svg?branch=master)](https://github.com/sandgorgon/9ed/actions/workflows/ci.yml?query=branch%3Amaster)

9ed is a terminal text editor that splits a file into **cards**: one
per function, type, Markdown section, config table, and so on. You
move between cards the way you'd move between paragraphs, open one to
edit it, and attach notes and flags to it. The file on disk stays
ordinary text, byte for byte — the cards are only how 9ed shows it.

```
>   preamble  package shop
    import    import "fmt"
    type      type Item struct {  ↩ 2
    func      func Total(cart []Item) int {  ⚑  ✎  ↩ 1
    func      func Receipt(cart []Item) {

shop.go  (5 cards)  —  j/k: move   gg/G: first/last   PgUp/PgDn: page   v: doc
```

*A Go file in 9ed's outline view. `Total` has a to-do flag (`⚑`) and a
note (`✎`), and one other card mentions it (`↩ 1`).*

It understands Go, Markdown, Python, Rust, JavaScript/TypeScript, C/C++,
Bash, Haskell, YAML, TOML and [`kyu`](https://github.com/sandgorgon/9sh);
any other file opens as a single card. It runs on Linux and macOS.

**Contents:** [Install](#install) ·
[A five-minute tour](#a-five-minute-tour) ·
[Editing](#editing) · [Saving](#saving) ·
[Supported languages](#supported-languages) ·
[Notes and flags](#notes-and-flags) ·
[Links and mentions](#links-and-mentions) ·
[Browsing directories](#browsing-directories) ·
[Several files at once](#several-files-at-once) ·
[Scripting 9ed](#scripting-9ed) ·
[Using 9ed with 9sh](#using-9ed-with-9sh) ·
[Key reference](#key-reference) · [Design notes](#design-notes)

New to 9ed? Install it and take [the tour](#a-five-minute-tour); every
section after it goes deeper, and the [Key reference](#key-reference)
lists every key (`?` shows them inside 9ed). For scripting 9ed and its
files, see [Scripting 9ed](#scripting-9ed). Changes are in the
[CHANGELOG](CHANGELOG.md); to work on 9ed itself, read
[CONTRIBUTING.md](CONTRIBUTING.md).

## Install

With Go 1.26 or newer:

```
go install github.com/sandgorgon/9ed/cmd/9ed@latest
```

Or download a binary from the
[Releases page](https://github.com/sandgorgon/9ed/releases). Each
release has archives for Linux and macOS on amd64 and arm64, each with
a `.sha256` checksum. For example, for v0.18.4 on 64-bit Linux:

```
curl -LO https://github.com/sandgorgon/9ed/releases/download/v0.18.4/9ed_v0.18.4_linux_amd64.tar.gz
tar xzf 9ed_v0.18.4_linux_amd64.tar.gz
mv 9ed_v0.18.4_linux_amd64/9ed ~/.local/bin/   # or anywhere on your PATH
```

Or build from source:

```
git clone https://github.com/sandgorgon/9ed.git && cd 9ed
go build -o 9ed ./cmd/9ed
```

## A five-minute tour

Open any file:

```
9ed main.go
```

You start in **Nav mode**, which shows the whole file, card after card:

![9ed's Nav mode: three Go cards, each marked by a bracket beside the line numbers; the current one, Total, is shaded, and Receipt's bracket is blue for unsaved changes](docs/images/nav-mode.png)

- A **bracket** beside the line numbers shows where each card starts
  and ends. The current card's is heavy (`┏ ┃ ┗`), and it's the one
  card with a shaded background.
- The bracket turns **blue** when the card has unsaved changes, and a
  `●` appears at the right of its first line.
- That line also ends with the card's kind (`func`, `H2`, `class`, ...)
  and its badges: `⚑` to do, `⚠` needs review, `✎` a note, `↩ N`
  mentions (see [Notes and flags](#notes-and-flags)).
- The status line names the current card.

- `j`/`k` (or the arrow keys) move to the next or previous card.
  `PgUp`/`PgDn` and the mouse wheel scroll, for reading a card taller
  than the screen.
- `v` switches to the **outline** — one row per card, as in the
  picture above — and back.
- `gg` goes to the first card and `G` to the last. Typing a number
  first, as in `42G`, goes to *line* 42 — handy for a compiler error.
- `/` searches the titles and text of every card.

Press `Enter` to edit the current card in **Edit mode**: a normal text
editor showing just that card. Type, select with the mouse or
`Shift`+arrows, `Ctrl+Z` to undo. `Esc` takes you back to Nav.

- `Ctrl+S` saves, from anywhere.
- `Ctrl+Q` quits. If there are unsaved changes it asks first: `s` saves
  and quits, `q` quits without saving, `Esc` cancels.
- `?` shows every key, any time.

Nothing is written until you save, and `u` in Nav undoes all unsaved
changes to the current card, so it's safe to experiment.

Two more ways to start:

- `9ed main.go:42` opens the file at line 42, the format compilers and
  `grep -n` print.
- `9ed` on its own, or `9ed some/dir`, opens a
  [directory browser](#browsing-directories) to pick a file from.

A file that doesn't exist yet opens empty and is created on the first
save, as long as its directory exists.

## Editing

**Inside a card.** Edit mode is an ordinary editor: `Ctrl+Z`/`Ctrl+Y`
undo and redo, `Ctrl+C`/`Ctrl+X`/`Ctrl+V` copy, cut and paste the
selection, and the mouse places the cursor or selects. `Ctrl+↑` and
`Ctrl+↓` move to the previous or next card without leaving Edit mode.

**Whole cards.** In Nav mode, `y` copies the current card, `x` cuts it
(empties it), and `p`/`P` paste a copy below or above. `o`/`O` insert a
new, empty card below or above and start editing it. Cards and
selections share one clipboard, so you can copy a card and paste it
into the middle of another. Copies also go to your terminal's
clipboard where the terminal allows it (OSC 52).

**Undoing.** `u` in Nav reverts the current card to how it was when the
file was opened or last saved. In Edit mode, `Ctrl+Z` undoes step by
step — cuts and pastes included — but its history is per visit: it's
lost when you leave the card. `u` still works then.

**Search and replace.** `/` in Nav starts a search: cards whose title
or text match are listed as you type, and `Enter` opens the current one
with the cursor on the first match and every match highlighted. Then
`Ctrl+N`/`Ctrl+P` go to the next or previous match anywhere in the
file. The query is a [regular
expression](https://pkg.go.dev/regexp/syntax) — plain words just work —
and it ignores case unless you type a capital letter: `walrus` finds
`Walrus`, `Walrus` finds only `Walrus`.

To replace, press `Ctrl+R` while searching and type the replacement,
then `Enter`. 9ed shows each match in turn: `y` replaces it, `n` skips
it, `a` replaces all the rest, and `q` stops.

**Long lines.** Markdown and plain text wrap long lines; code doesn't,
and scrolls sideways instead. `w` in Nav (or `Ctrl+W` in Edit mode)
switches. Wrapping only affects the display, never the file.

**Theme.** 9ed draws every color itself, text and background included,
so it looks the same in any terminal, whatever your terminal's own
color scheme. `t` switches between its light and dark themes. 9ed
starts light if your terminal says its background is light (through
`$COLORFGBG`, which many terminals don't set), and dark otherwise.

**Mouse.** In Nav, click a card to edit it and use the wheel to scroll.
In Edit mode, click to place the cursor and drag to select.

## Saving

`Ctrl+S` writes the whole file in one step — to a temporary file that
then replaces the original — so a crash mid-save never leaves a
half-written file. Saving through a symlink writes the file it points
to.

If another program changed the file since 9ed opened it (a `git pull`,
another editor), 9ed won't overwrite it. The status line says so; then
`Ctrl+S` again overwrites their version with yours, or `Ctrl+L`
reloads theirs and drops your edits. `Ctrl+L` also reloads at any other
time, as long as you have no unsaved edits.

While there are unsaved changes, the status line and your terminal's
title say `[unsaved]` (`9ed: main.go [unsaved]`), and each changed card
is marked `●` in Nav.

## Supported languages

9ed picks how to split a file by its extension. A file without one it
knows is recognized by name or by its `#!` line: `.bashrc`,
`.bash_profile`, `.bash_login`, `.bash_logout`, `.bash_aliases`,
`.profile`, `/etc/profile` and `/etc/bash.bashrc` are shell, and so is
a script starting `#!/bin/sh`, `#!/usr/bin/env bash` (or `dash`, `ksh`,
`mksh`, `ash`); a `#!/usr/bin/env 9sh` script is kyu.

| Language | Extensions | One card per |
|---|---|---|
| Go | `.go` | declaration (func, type, var/const block), plus the package clause and imports |
| Markdown | `.md`, `.markdown` | heading and the text under it |
| Python | `.py`, `.pyi`, `.pyw` | `def`, `class`, `if __name__ == ...`; runs of imports and of short statements are grouped |
| Rust | `.rs` | `fn`, `struct`, `enum`, `trait`, `impl`, `mod`, `macro_rules!`, ...; `use` lines are grouped |
| JavaScript / TypeScript | `.js`, `.mjs`, `.cjs`, `.jsx`, `.ts`, `.mts`, `.cts`, `.tsx` | function, class, interface, type, enum, `const`/`let`/`var`; imports are grouped |
| C / C++ | `.c`, `.h`, `.cc`, `.cpp`, `.cxx`, `.hh`, `.hpp`, `.hxx` | function, struct/class, declaration, run of `#` directives |
| Bash | `.sh`, `.bash`, and by name or `#!` (above) | function; top-level code after a function is a card of its own (`top-level`) |
| Haskell | `.hs` | top-level declaration or function |
| YAML | `.yaml`, `.yml` | top-level key or list item |
| TOML | `.toml` | `[table]` and `[[array]]` |
| kyu | `.kyu`, `.ky` | top-level statement |
| anything else | | the whole file is one card |

Comments, decorators and attributes directly above a declaration belong
to its card. Whatever comes before the first card (a license header, a
module docstring) is a card of its own, the **preamble**.

Go and kyu are split with a real parser. A kyu file that doesn't parse
is one card, and the status line says why, as 9sh would:
`kyu: line 2: echo is a function: write echo("hi") (shown as one card)`.
The others use rules based on what starts at the left margin — reliable
for normally formatted code, but unusual layouts (a minified JavaScript
file, everything wrapped in one function) may come out as one big card.
For shell, a heredoc's text is skipped, so a `help() {` line in a
usage message isn't taken for a function.

Every language gets syntax highlighting, in Nav mode and Edit mode. In
shell, a heredoc's text is colored as one string, and `#` starts a
comment only at the start of a word, as in the shell (so a URL's
`#fragment` isn't one).

## Notes and flags

You can attach to any card:

- **A note** — `n` opens the card's note, in Markdown, full-screen.
  `Esc` goes back.
- **Two flags** — `f` toggles **to do** (`⚑`) and `r` toggles **needs
  review** (`⚠`).

Cards with a note show `✎`. In the document view each badge has its
own color, at the right of the card's first line; in the outline (`v`)
a flagged or annotated card's whole row is tinted so it stands out. 9ed also shows **`↩ N`** on a card when N other cards
mention its name (see [Links and mentions](#links-and-mentions)).

Notes and flags are saved next to the file, in `<file>.9an` — for
`main.go`, `main.go.9an` — when you press `Ctrl+S`. It's plain
Markdown, one section per card:

```
# func: func Total(cart []Item) int {
flags: todo
Handle discounts.
```

so it reads well on its own and can be committed alongside the code.

A note belongs to a card by its kind and title. If you rename a card,
its note is **orphaned**: still in the `.9an` file, but not shown on
any card. The status line counts these ("1 orphaned note (N)"). Press
`N` to list them: `Enter` attaches the selected note to the current
card, `d` deletes it. When two cards have the same title (two
`func init()`), each keeps its own note.

## Links and mentions

`l` in Nav lists the links in the current card, and `Enter` follows
one. A link is:

- `path/to/file.go:42` — a file at a line
- `file.go#Name` or `README.md#install` — a file at a card or heading
- `[text](target)` — a Markdown link to any of these
- `@see Name` or `ref: Name` — the card named `Name` in this file
  (`@see file.go:Name` for another file)
- `https://...` — listed, but 9ed doesn't open web pages

In code, only comments are searched for links. A bare `file.go:42` only
counts if that file exists, so `example.com:443` isn't taken for one.
A relative path is looked up from the file's own folder and then each
folder above it, so `deck/golang.go:27` written relative to the
project root works from anywhere in the project.

After the links, the list shows the **cards that mention this one** —
the cards behind its `↩ N` — and `Enter` jumps to one. Mentions are
found by name, so a comment or string with the same word counts too.

Following a link to another file opens it in place of the current one
(9ed edits one file at a time — see [Several files at
once](#several-files-at-once)). Save first: 9ed won't drop unsaved
changes to follow a link. If another 9ed already has that file open,
the link goes there instead and its cursor jumps, leaving this one
untouched.

**`Ctrl+O` goes back** to where you followed a link from, as many steps
as you like.

## Browsing directories

`9ed` on its own lists the current directory, and `9ed some/dir` lists
that one. `j`/`k` move, `Enter` opens a file or goes into a directory,
`Backspace` (or `h`, `←`) goes up, and `q` quits without opening
anything.

## Several files at once

Each 9ed edits one file. For several files, run several 9eds — in
terminal tabs, or panes of a terminal multiplexer such as
[9mux](https://github.com/sandgorgon/9mux) or tmux.

They know about each other. `b` in Nav lists the other running 9eds
and the file each has open; `Enter` shows one's status, and then
typing a line number and `Enter` makes *that* 9ed jump to the line.
And as above, following a link to a file another 9ed has open jumps
there instead of opening it twice.

## Scripting 9ed

Each running 9ed serves its file as a small file system over
[9P](https://9p.io/sys/man/5/0intro), on a Unix socket only you can
open: `$XDG_RUNTIME_DIR/9ed/<pid>.sock` (or `/tmp/9ed-<uid>/<pid>.sock`
when `XDG_RUNTIME_DIR` isn't set). Any 9P client can read and change
the buffer by reading and writing these files:

| File | |
|---|---|
| `/tag` | the file name, the number of cards, and `unsaved` if there are unsaved changes |
| `/body` | the whole file as it would be saved now |
| `/cards/<n>/title`, `/cards/<n>/lang` | card `n`'s title and kind (numbered from 0) |
| `/cards/<n>/body` | card `n`'s text; writing it replaces the card's text, unsaved |
| `/goto` | write `42` to jump to line 42, or `/path/to/file:42` to jump only if that's the open file |
| `/ctl` | write `save`, `save!`, `reload` or `reload!` |

`/ctl` does what the keys do: `save` is `Ctrl+S` and refuses to
overwrite a file changed on disk, `save!` overwrites it; `reload`
re-reads the file and refuses if there are unsaved changes, `reload!`
drops them. Closing `/ctl`, `/goto` or a card's `body` after writing
waits until 9ed has done it, and fails with the reason if it couldn't
— so a script that writes a card and then `save` knows the file is on
disk once that close returns.

A write meant for one file is refused if the 9ed has since switched to
another (by following a link), rather than landing in the wrong file.

## Using 9ed with 9sh

[9sh](https://github.com/sandgorgon/9sh) is a shell with a Plan 9-style
namespace: you can bind directories, other machines and services to
names like `/p` or `/n/host`. Outside 9sh — or under a 9sh not started
with `-listen-unix` — nothing in this section applies, and 9ed opens
files like any editor.

Started as `9sh -listen-unix <socket>`, 9sh tells the programs it runs
where its namespace is (`$_9SH_UNIX_SOCK`), and 9ed uses it:

- A **relative path** (`9ed foo.go`) is a file on disk, in the current
  directory — the one 9sh's `cd()` put you in.
- An **absolute path** whose first part is a name in the namespace
  (`9ed /p/x.go`, `9ed /local/notes.md`) is read and saved through the
  namespace, so it sees whatever `/p` is bound to.
- Any other absolute path (`9ed /etc/hosts`) is a file on disk.

The same rules apply to links and to the directory browser (`9ed /p`
lists `/p` in the namespace), except that a relative link is looked up
from the file it's in: a link to `b.md` in `/p/docs/a.md` means
`/p/docs/b.md`. Saving through the namespace is just as crash-safe as
saving to disk. If 9sh's socket is set but doesn't answer, the status
line says so and every path is treated as a file on disk.

Following a link only hands off to another 9ed for a namespace file if
that 9ed runs in the same 9sh session, since `/p` can mean different
things in different sessions.

## Key reference

`?` shows all of this inside 9ed.

**Anywhere:**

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
| `Enter` | Edit the current card |
| `o` / `O` | Insert a new card below / above |
| `n` | Edit the card's note |
| `N` | List orphaned notes |
| `f` | Toggle the card's **to do** flag |
| `r` | Toggle the card's **needs review** flag |
| `u` | Revert unsaved changes to this card |
| `y` | Copy card |
| `x` | Cut card |
| `p` / `P` | Paste card below / above |
| `/` | Search (and `Ctrl+R` in it to replace) |
| `l` | Links in this card, and cards that mention it |
| `Ctrl+O` | Back to where a link was followed from |
| `b` | Other running 9eds |
| `t` | Light / dark theme |
| `w` | Line wrap on / off |
| `q` | Quit |
| `?` | Help |

**Edit mode:**

| Key | Action |
|---|---|
| `Esc` | Back to Nav |
| `Ctrl+↑` / `Ctrl+↓` | Previous / next card, staying in Edit mode |
| `Ctrl+N` / `Ctrl+P` | Next / previous search match |
| `Ctrl+Z` / `Ctrl+Y` | Undo / redo |
| `Ctrl+C` / `Ctrl+X` / `Ctrl+V` | Copy / cut / paste the selection |
| `Ctrl+W` | Line wrap on / off |
| `Ctrl+O` | Back to where a link was followed from |

**Search** (`/`):

| Key | Action |
|---|---|
| type | The search pattern |
| `Ctrl+R` | Switch between the pattern and the replacement |
| `Enter` | Go to the match, or start replacing if a replacement is set |
| `Esc` | Cancel |

**Replacing:**

| Key | Action |
|---|---|
| `y` | Replace this match |
| `n` | Skip it |
| `a` | Replace all the rest |
| `q` / `Esc` | Stop |

**Note** (`n`): `Esc` back to Nav, `Ctrl+S` save.

**Link list** (`l`), **orphaned notes** (`N`) and **other 9eds** (`b`):
`j`/`k` move, `Enter` follows / attaches / shows, `q` goes back. In the
orphaned notes, `d` deletes the selected note. Showing another 9ed,
type a line number and `Enter` to make it jump there; `Esc` goes back
to the list.

**Directory browser:** `j`/`k` move, `Enter` opens, `Backspace` (or
`h`, `←`) goes up, `q` quits.

## Design notes

- **Plain text on disk.** 9ed never changes a file's format. Cards are
  recomputed from the text each time; an untouched card is saved
  exactly as it was read. Notes live in a separate `.9an` file.
- **One file per process.** A 9ed is one buffer. Instead of tabs and
  windows inside the editor, use several 9eds; they find each other
  through small files in the runtime directory above.
- **Files as the API.** Everything a script can do goes through the 9P
  files in [Scripting 9ed](#scripting-9ed), not an editor-specific
  plugin interface.
- **Local only.** 9ed's 9P server listens on a Unix socket readable
  only by you, never on the network. To reach a 9ed from another
  machine, bind it into a 9sh namespace and let 9sh's authenticated
  network sharing carry it (see
  [`upstream-specs/9sh-bind-local-unix-socket-9p-server.md`](upstream-specs/9sh-bind-local-unix-socket-9p-server.md)).
- **Dependencies.** Only the Go standard library and three sibling
  modules: [`tui`](https://github.com/sandgorgon/tui) (the terminal
  UI), [`9p`](https://github.com/sandgorgon/9p) (the 9P server and
  client) and [`9sh`](https://github.com/sandgorgon/9sh) (its namespace
  socket, and the kyu parser). `go.mod` has the exact versions.
- **Limits.** Splitting for most languages is rule-based, not a full
  parser (see [Supported languages](#supported-languages)), and
  "mentions" are found by name, not by what the code means. Edit
  mode's undo history doesn't survive leaving a card.

Changes in each release are listed in [CHANGELOG.md](CHANGELOG.md).

<!-- 9-family:start (the same text is in every 9-family README; edit all of them together) -->
## The 9 family

This repository is one of a set of programs and libraries that bring
Plan 9's ideas (everything is a file, a per-process namespace built
with `bind`, and the 9P protocol between programs and machines) to an
ordinary Linux or macOS terminal. Each one is useful alone.

| Repository | What it is |
|---|---|
| [9sh](https://github.com/sandgorgon/9sh) | A login shell with a per-process namespace and the kyu scripting language. The others meet in its namespace. **Start here.** |
| [9mux](https://github.com/sandgorgon/9mux) | A terminal multiplexer whose panes can also browse a 9P server: files, 9sh's jobs, its history. |
| [9ed](https://github.com/sandgorgon/9ed) | A text editor that shows a file as cards (functions, sections) and reads and writes through 9sh's namespace. |
| [9vcs](https://github.com/sandgorgon/9vcs) | Version control for a small team, built on 9P, with no hosting platform. |
| [9ramfs](https://github.com/sandgorgon/9ramfs) | An in-memory 9P file server: scratch space to bind into 9sh or share with another machine. |
| [9p](https://github.com/sandgorgon/9p) | The Go library for the 9P protocol that all of them use (client, server, namespaces), plus the small `9pc` and `9ps` tools. |
| [9auth](https://github.com/sandgorgon/9auth) | The Go library for the identity and peer trust they share for mutual TLS between machines. |
| [tui](https://github.com/sandgorgon/tui) | The Go terminal-UI library that 9sh, 9mux and 9ed are drawn with. |

**Getting started:** install 9sh first and read its
[guide](https://github.com/sandgorgon/9sh/blob/master/docs/guide.md),
then add the others as you need them.

**Versions that work together.** They talk to each other over 9P, and
not every mix of old and new releases works (9vcs v0.2, for example,
needs 9sh v0.24.0 or later to find a repository through 9sh's
namespace). This set is tested together: 9ramfs's end-to-end tests
run 9sh, 9ed, `9pc` and 9vcs's storage against 9ramfs at exactly these
versions. 9mux, which runs without the others, is tested on its own.

| 9sh | 9ed | 9mux | 9vcs | 9ramfs | 9p (`9pc`, `9ps`) | 9auth | tui |
|---|---|---|---|---|---|---|---|
| v0.26.1 | v0.19.0 | v0.6.4 | v0.2.2 | v0.1.2 | v0.12.3 | v0.2.1 | v0.20.0 |
<!-- 9-family:end -->

## License

MIT — see [`LICENSE`](LICENSE).
