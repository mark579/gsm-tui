package ui

import (
	"bytes"
	"testing"
)

func TestCopyCompletionAfterQuit(t *testing.T) {
	for _, before := range []bool{true, false} {
		h := loaded(t, fixture()).to("api-key", 0)
		next, cmd := h.m.Update(keys("c")[0])
		h.m = next.(Model)
		if before {
			cmd()
		} // helper finished but Bubble Tea never received its message
		if err := h.m.Close(); err != nil {
			t.Fatal(err)
		}
		if !before {
			cmd()
		} // the read finished after shutdown
		if h.clip.board != nil {
			t.Fatal("copy survived shutdown")
		}
	}
}

func TestOutOfOrderCopies(t *testing.T) {
	h := loaded(t, fixture()).to("api-key", 0)
	next, older := h.m.Update(keys("c")[0])
	h.m = next.(Model)
	h.to("api-key", 1).act(keys("c")[0])
	h.m = update(h.m, older())
	if !bytes.Equal(h.clip.board, []byte("val-staging")) {
		t.Fatal("late copy replaced newer clipboard contents")
	}
	mustContain(t, h.text(), "staging v4")
}

func TestOldExpiryCannotClearRepeatedCopy(t *testing.T) {
	h := loaded(t, fixture()).to("api-key", 0).act(keys("c")[0])
	h.clock.t = now.Add(copyLifetime)
	next, expire := h.m.Update(copyTickMsg{})
	h.m = next.(Model)
	h.act(keys("c")[0])
	h.m = update(h.m, expire())
	if h.clip.board == nil || len(h.clip.clearIfs) > 0 {
		t.Fatal("old deadline cleared a new copy with identical contents")
	}
	mustContain(t, h.text(), "clipboard clears in 30s")
}

func TestExitPreservesUnrelatedClipboard(t *testing.T) {
	h := loaded(t, fixture()).to("api-key", 0).act(keys("c")[0])
	h.clip.board = []byte("unrelated")
	if err := h.m.Close(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(h.clip.board, []byte("unrelated")) {
		t.Fatal("quit changed newer contents")
	}
}
