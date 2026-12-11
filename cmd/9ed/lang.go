package main

import (
	"bytes"
	"path"
	"path/filepath"
	"strings"
)

// langExt is the extension that picks path's card splitter and
// highlighter (see segmenterFor and highlightsFor): its own extension
// when it has one 9ed knows, and otherwise one inferred from the name
// or the first line, so that the many files that don't say what they
// are by extension still read as what they are:
//
//   - shell startup files by name: .bashrc, .bash_profile, .bash_login,
//     .bash_logout, .bash_aliases, .profile, /etc/profile and
//     /etc/bash.bashrc;
//   - a script by its #! line: sh, bash, dash, ksh, mksh or ash (run
//     directly or through env) is shell, and 9sh is kyu.
//
// Anything else keeps its own extension, which may be one 9ed doesn't
// know (a single plain card).
func langExt(p string, src []byte) string {
	ext := filepath.Ext(p)
	if knownExt[ext] {
		return ext
	}
	switch base := path.Base(filepath.ToSlash(p)); base {
	case ".bashrc", ".bash_profile", ".bash_login", ".bash_logout", ".bash_aliases", ".profile", "bash.bashrc":
		return ".sh"
	case "profile":
		if strings.HasSuffix(filepath.ToSlash(p), "/etc/profile") {
			return ".sh"
		}
	}
	switch shebangInterp(src) {
	case "sh", "bash", "dash", "ksh", "mksh", "ash":
		return ".sh"
	case "9sh":
		return ".ky"
	}
	return ext
}

// knownExt are the extensions segmenterFor and highlightsFor handle.
var knownExt = map[string]bool{
	".go": true, ".md": true, ".markdown": true, ".sh": true, ".bash": true,
	".c": true, ".h": true, ".cc": true, ".cpp": true, ".cxx": true, ".hh": true, ".hpp": true, ".hxx": true,
	".hs": true, ".kyu": true, ".ky": true, ".py": true, ".pyi": true, ".pyw": true, ".rs": true,
	".js": true, ".mjs": true, ".cjs": true, ".jsx": true, ".ts": true, ".mts": true, ".cts": true, ".tsx": true,
	".yaml": true, ".yml": true, ".toml": true,
}

// shebangInterp is the program a "#!" first line runs — the base name
// of its first word, or for "#!/usr/bin/env [-S] [-flags] prog", of
// prog — or "" when src has no such line.
func shebangInterp(src []byte) string {
	if !bytes.HasPrefix(src, []byte("#!")) {
		return ""
	}
	line, _, _ := bytes.Cut(src[2:], []byte("\n"))
	fields := strings.Fields(string(line))
	if len(fields) == 0 {
		return ""
	}
	prog := path.Base(fields[0])
	if prog == "env" {
		prog = ""
		for _, f := range fields[1:] {
			if strings.HasPrefix(f, "-") || strings.Contains(f, "=") {
				continue // a flag, or env's NAME=value
			}
			prog = path.Base(f)
			break
		}
	}
	return prog
}
