package main

import (
	"testing"

	"github.com/sandgorgon/tui/cell"
	"github.com/sandgorgon/tui/style"
)

// bashTokens is what bashHighlights colors in src, as role/text pairs.
func bashTokens(src string) map[string]string {
	theme := style.DefaultDark()
	roles := map[cell.Style]string{}
	for _, name := range []string{"comment", "string", "variable", "keyword", "builtin", "number"} {
		st, _ := regexGroupStyle(name, theme)
		roles[st] = name
	}
	runes := []rune(src)
	got := map[string]string{}
	for _, sp := range bashHighlights(src, theme) {
		got[string(runes[sp.Start:sp.End])] = roles[sp.Style]
	}
	return got
}

func TestBashHighlights(t *testing.T) {
	src := "url=http://example.com/page#section\n" +
		"echo hi # a comment\n" +
		"n=$# m=${#arr[@]} k=${v#pre}\n" +
		"cat <<EOF\nDon't forget: it's done\nif then\nEOF\n" +
		"if true; then echo 'x'; fi\n"
	got := bashTokens(src)
	if role, ok := got["#section"]; ok {
		t.Errorf("#section in a URL is part of the word, got %s", role)
	}
	if got["# a comment"] != "comment" {
		t.Errorf("a # after a space starts a comment; got %v", got)
	}
	for _, v := range []string{"$#", "${#arr[@]}", "${v#pre}"} {
		if got[v] != "variable" {
			t.Errorf("%s should be a variable, got %q", v, got[v])
		}
	}
	if got["Don't forget: it's done\nif then\nEOF\n"] != "string" {
		t.Errorf("the heredoc body should be one string; got %v", got)
	}
	if _, ok := got["'t forget: it'"]; ok {
		t.Error("an apostrophe in a heredoc must not start a quote")
	}
	if got["'x'"] != "string" || got["fi"] != "keyword" {
		t.Errorf("code after the heredoc is highlighted as usual; got %v", got)
	}
}
