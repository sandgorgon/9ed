package main

import (
	"reflect"
	"testing"

	"github.com/sandgorgon/9ed/deck"
)

// mentionModel is a Go file where Alpha is mentioned by Beta and Gamma.
func mentionModel() *model {
	src := []byte("package p\n\n" +
		"func Alpha() {}\n\n" +
		"func Beta() { Alpha() }\n\n" +
		"func Gamma() { Alpha() }\n")
	cards := deck.GoSegmenter{}.Segment(src) // 0 preamble, 1 Alpha, 2 Beta, 3 Gamma
	m := &model{loc: resolveArg("f.go"), path: "f.go", src: src, cards: cards, view: &bufferView{}, cursor: 1}
	m.refs = deck.References(src, cards)
	return m
}

func mentionCards(m *model) []int {
	var out []int
	for _, e := range m.linkList {
		if e.refBy {
			out = append(out, e.card)
		}
	}
	return out
}

// TestPickerListsMentions: the picker lists the cards behind the ↩
// badge, and following one is a jump Ctrl+O comes back from.
func TestPickerListsMentions(t *testing.T) {
	m := mentionModel()
	m.Update(startLinkPickerMsg{})
	if got := mentionCards(m); !reflect.DeepEqual(got, []int{2, 3}) {
		t.Fatalf("mentions = %v, want Beta and Gamma (2, 3)", got)
	}
	for i, e := range m.linkList {
		if e.refBy && e.card == 3 {
			m.linkCursor = i
		}
	}
	m.followLink()
	if m.cursor != 3 || m.pickingLinks {
		t.Fatalf("cursor=%d picking=%v, want on Gamma with the picker closed", m.cursor, m.pickingLinks)
	}
	m.goBack()
	if m.cursor != 1 || len(m.backStack) != 0 {
		t.Errorf("after ^o: cursor=%d stack=%d, want back on Alpha", m.cursor, len(m.backStack))
	}
}

// TestMentionsSeeUnsavedEdits: a mention typed but not saved is listed.
func TestMentionsSeeUnsavedEdits(t *testing.T) {
	m := mentionModel()
	m.setEdited(0, "package p\n\n// Alpha is the entry point.\n")
	m.Update(startLinkPickerMsg{})
	if got := mentionCards(m); !reflect.DeepEqual(got, []int{0, 2, 3}) {
		t.Errorf("mentions = %v, want the edited preamble too", got)
	}
}

// TestRefsFollowInsertAndRemove: inserting or abandoning a card keeps
// each ↩ count on the card it belongs to.
func TestRefsFollowInsertAndRemove(t *testing.T) {
	m := mentionModel()
	want := m.refs
	m.insertCard(2, m.cards[2].Span[0]) // before Beta
	if len(m.refs) != 5 || !reflect.DeepEqual(m.refs[1], []int{3, 4}) || m.refs[2] != nil {
		t.Fatalf("after insert: refs = %v, want Alpha mentioned by 3 and 4 and nothing on the new card", m.refs)
	}
	m.removeCard(2)
	if !reflect.DeepEqual(m.refs, want) {
		t.Errorf("after remove: refs = %v, want %v", m.refs, want)
	}
	m.insertCard(len(m.cards), len(m.src)) // at the end
	if len(m.refs) != len(m.cards) || m.refs[len(m.refs)-1] != nil {
		t.Errorf("after appending a card: refs = %v for %d cards", m.refs, len(m.cards))
	}
}
