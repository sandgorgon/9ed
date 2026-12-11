# Contributing to 9ed

Thanks for helping. This is what you need to know before sending a
change.

## Getting started

```
git clone https://github.com/sandgorgon/9ed
cd 9ed
go build ./cmd/9ed
./9ed README.md
go test ./...
```

You need Go 1.26 or later. 9ed is developed on Linux; macOS builds,
and reports from real Mac hardware are welcome.

## Branches and releases

- Work happens on `develop`. Branch from it and open a pull request
  against it; CI must pass.
- `master` holds releases. A release adds a dated section to the
  CHANGELOG on `develop`, merges `develop` into `master` in a pull
  request, and tags `vX.Y.Z` (annotated) on `master`, which builds the
  binaries and publishes the release. `master` is then merged back into
  `develop`.

## Before you send a pull request

```
gofmt -l .                # prints nothing
go vet ./...
go test -race ./...
```

CI runs the same.

## Where things live

| Directory | What |
|---|---|
| `cmd/9ed` | The editor: views, keys, saving, the 9P server, links, the namespace, highlighting. |
| `deck/` | Splitting a file into cards, one splitter per language. |
| `notes/` | Notes and flags, and the `.9an` format. |
| `upstream-specs/` | Changes 9ed asked of its sibling repositories, and why. |

A new language is a splitter (a `Segmenter`) in `deck/`, with sample
files in `deck/testdata/<language>/` and tests. Add it to the table in
`deck/fuzz_test.go`, whose fuzz test checks that every splitter's
cards cover the file exactly, with no gaps and no overlaps.

## Documentation

The README is 9ed's guide and its reference. Every user-visible change
belongs there as well as in the code:

- A key: the [Key reference](README.md#key-reference) and the `?`
  screen, which list the same keys.
- A 9P file or `/ctl` command: [Scripting 9ed](README.md#scripting-9ed).
- A language: [Supported languages](README.md#supported-languages).
- The [CHANGELOG](CHANGELOG.md): what changed for the user, and why.
- The "The 9 family" section of the README is the same in every
  9-family repository, between `9-family:start` and `9-family:end`
  markers. Change it in all of them at once.

## Reporting a problem

Open an issue with `9ed -version`, your terminal, the kind of file
(a small sample helps when cards split wrongly), what you did, what you
expected and what happened.
