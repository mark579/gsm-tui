package ui

import (
	"crypto/sha256"
	"sync"

	tea "charm.land/bubbletea/v2"
)

// copySession belongs to the running program. Commands can complete after the
// last Update, so record ownership before returning a message to Bubble Tea.
// Only helper operations and shutdown take the lock, never Update or View.
type copySession struct {
	mu        sync.Mutex
	closed    bool
	lastWrite int
	owned     *pendingCopy
}

func (s *copySession) write(clip Clipboard, p *pendingCopy, v []byte) tea.Msg {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || p.seq <= s.lastWrite {
		return nil
	}
	p.sum = sha256.Sum256(v)
	if err := clip.Write(v); err != nil {
		return copyMsg{pending: p, err: err}
	}
	s.lastWrite = p.seq
	s.owned = p
	return copyMsg{pending: p}
}

func (s *copySession) expire(clip Clipboard, p *pendingCopy) tea.Msg {
	s.mu.Lock()
	defer s.mu.Unlock()
	// A second copy can have identical bytes and a later deadline.
	if s.closed || s.owned != p {
		return nil
	}
	cleared, err := clip.ClearIf(p.sum)
	// Retry unverified cleanup once on exit.
	if err == nil {
		s.owned = nil
	}
	return copyClearedMsg{cleared: cleared, err: err}
}

func (s *copySession) close(clip Clipboard) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	if s.owned == nil {
		return nil
	}
	_, err := clip.ClearIf(s.owned.sum)
	s.owned = nil
	return err
}
