package ui

import (
	"bytes"
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/mark579/gsm-tui/internal/gsm"
)

const marker = "synthetic-opaque-marker"

type readCall struct {
	project, secret string
	version         int
}

// The harness executes commands synchronously. Only record metadata.
type recordingClient struct {
	*gsm.Fake
	reads []readCall
	deny  bool
}

func (c *recordingClient) Access(ctx context.Context, project, secret string, version int) ([]byte, error) {
	c.reads = append(c.reads, readCall{project, secret, version})
	if c.deny {
		return nil, status.Error(codes.PermissionDenied, marker)
	}
	return c.Fake.Access(ctx, project, secret, version)
}

func (c *recordingClient) check(t *testing.T, h *harness, action string, want ...readCall) {
	t.Helper()
	if !slices.Equal(c.reads, want) {
		t.Fatalf("%s: value reads %v, expected %v", action, c.reads, want)
	}
	c.reads = nil
	if strings.Contains(h.text(), marker) {
		t.Fatalf("%s: value appeared in terminal output", action)
	}
}

func recorded(t *testing.T) (*harness, *recordingClient) {
	t.Helper()
	c := &recordingClient{Fake: fixture()}
	for i, e := range envs {
		c.Put(e.Project, "sample", hist(i+1, 1, "KEY="+marker)...)
	}
	h := loaded(t, c)
	h.m.deps.EditDir = t.TempDir()
	return h, c
}

func TestMetadataActionsDoNotReadValues(t *testing.T) {
	h, c := recorded(t)
	c.check(t, h, "load")
	next, refresh := h.m.Update(keys("r")[0])
	h.m = next.(Model)
	loads := refresh().(tea.BatchMsg)[0]().(tea.BatchMsg)
	for _, load := range loads {
		h.m = update(h.m, load())
	}
	c.check(t, h, "refresh")
	h.press(keys("/sample")...).press(enter)
	c.check(t, h, "filter")
	h.act(enter)
	c.check(t, h, "versions")
	h.press(esc).press(keys("p")...).press(enter)
	if h.m.screen != screenReview {
		t.Fatal("expected promotion review")
	}
	c.check(t, h, "promotion review")
	h.press(esc)
	c.check(t, h, "cancel promotion")
	h.act(enter).press(keys("x")...).press(tab).act(enter)
	c.check(t, h, "disable")
}

func TestIntentionalReads(t *testing.T) {
	h, c := recorded(t)
	dev := readCall{"p-dev", "sample", 1}
	stg := readCall{"p-stg", "sample", 2}
	prod := readCall{"p-prd", "sample", 3}
	h.to("sample", 1).act(keys("v")[0])
	c.check(t, h, "masked reveal", stg)
	h.press(keys("v")...)
	if !strings.Contains(h.text(), marker) {
		t.Fatal("explicit reveal did not display the value")
	}
	h.press(esc)
	c.check(t, h, "close reveal")
	h.act(keys("=")[0])
	c.check(t, h, "compare", dev, stg, prod)
	h.press(esc).act(keys("d")[0])
	c.check(t, h, "key diff", dev, stg, prod)
	h.press(esc).act(keys("c")[0])
	c.check(t, h, "copy", stg)
	if !bytes.Contains(h.clip.board, []byte(marker)) {
		t.Fatal("copy did not reach the fake clipboard")
	}
	h.act(keys("a")[0])
	c.check(t, h, "editor prefill", stg)
	edit := h.m.edit
	if edit == nil || edit.session == nil {
		t.Fatal("editor did not start")
	}
	path := edit.session.Path()
	initial, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(initial, []byte(marker)) {
		t.Fatal("missing editor prefill")
	}
	if err := os.WriteFile(path, []byte(marker+"-edit"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.m = update(h.m, finishEdit(edit.seq, edit.session)(nil))
	if h.m.screen != screenReview {
		t.Fatal("expected add review")
	}
	c.check(t, h, "add review")
	h.press(esc)
	c.check(t, h, "cancel add")
	h.press(keys("p")...).press(enter, tab).act(enter)
	c.check(t, h, "promote", stg)
}

func TestVersionReads(t *testing.T) {
	h, c := recorded(t)
	c.Put("p-stg", "sample", gsm.FakeVersion{State: gsm.StateEnabled, Payload: []byte(marker)}, gsm.FakeVersion{State: gsm.StateEnabled, Payload: []byte("other")})
	h.to("sample", 1).act(enter).press(down).press(keys("b")...)
	c.check(t, h, "rollback review")
	h.press(tab).act(enter)
	c.check(t, h, "rollback", readCall{"p-stg", "sample", 1})
}

func TestDeniedAndLateReads(t *testing.T) {
	for _, key := range []string{"v", "a", "c", "p"} {
		t.Run(key, func(t *testing.T) {
			h, c := recorded(t)
			c.deny = true
			h.to("sample", 0)
			if key == "p" {
				h.press(keys("p")...).press(enter, tab).act(enter)
			} else {
				h.act(keys(key)[0])
			}
			c.check(t, h, "denied "+key, readCall{"p-dev", "sample", 1})
			if !strings.Contains(h.text(), "denied") {
				t.Fatal("missing denial status")
			}
		})
	}
	h, c := recorded(t)
	next, cmd := h.to("sample", 0).m.Update(keys("v")[0])
	h.m = update(next.(Model), esc)
	late := cmd().(tea.BatchMsg)[0]().(revealMsg)
	h.m = update(h.m, late)
	c.check(t, h, "late reveal", readCall{"p-dev", "sample", 1})
	if len(bytes.Trim(late.value, "\x00")) != 0 {
		t.Fatal("late read buffer retained data")
	}
}
