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

<!-- 9-release-policy:start (the same text is in every 9-family CONTRIBUTING; edit all of them together) -->
## When to release

This repository is one of the [9 family](README.md#the-9-family),
which releases by one policy, so a release always means something to
the people who install it:

- **Keep the development branch current; release for users.**
  Dependency bumps, test pins and documentation can land at any time.
  A release is tagged only for a change this project's users would
  notice: a feature, a fix, a breaking change, or a fix in a dependency
  that reaches them. A change that is only a dependency bump or only
  documentation waits for the next real release. (Go builds with the
  newest version of a library that anything requires, so a program
  needn't be released just to use a newer library.)
- **Batch.** Let changes collect, and release related repositories
  together, as one set, rather than one release per change.
- **Make breaking changes stand out.** A change that can break a user's
  setup or scripts goes first in its CHANGELOG entry, under
  `### Breaking`, with the one line that fixes it. Group them into as
  few releases as possible.
- **Check what users will see.** A change to how something looks is
  checked on screen, in both light and dark terminals, before its
  release, not only by tests.
- **After a release,** update the versions in 9ramfs's `e2e/go.mod` and
  run its end-to-end tests. That file is the one record of which versions
  were tested together, so don't repeat them in a README.
- **Say when a release needs a newer sibling,** in its CHANGELOG entry:
  which one, and from what version.
<!-- 9-release-policy:end -->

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
