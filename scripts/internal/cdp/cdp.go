// Package cdp is a small DevTools protocol client over a pipe (--remote-debugging-pipe), so that the browser tests can
// drive headless Chromium in real time and with its default process model, without a dependency.
package cdp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

// ReplyError is the error of a command that the browser refused.
type ReplyError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Msg is an event of the browser or the reply to a command.
type Msg struct {
	ID        *int            `json:"id,omitempty"`
	Method    string          `json:"method,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     *ReplyError     `json:"error,omitempty"`
}

// Browser is a running headless browser.
type Browser struct {
	cmd  *exec.Cmd
	cmdW *os.File
	resR *os.File

	writeMu sync.Mutex

	mu       sync.Mutex
	nextID   int
	pending  map[int]chan Msg
	events   []Msg
	notifyCh chan struct{}
	closedCh chan struct{}
	closed   bool
}

// Start runs exe headless with a profile in userDataDir and a DevTools pipe. log gets what the browser prints.
// --lang=<language> among extraArgs makes that the language of the browser, on Linux only.
func Start(ctx context.Context, exe, userDataDir string, log io.Writer, extraArgs ...string) (*Browser, error) {
	cmd, cmdW, resR, err := startChromiumPipe(ctx, exe, userDataDir, log, extraArgs)
	if err != nil {
		return nil, err
	}
	b := &Browser{
		cmd:      cmd,
		cmdW:     cmdW,
		resR:     resR,
		pending:  make(map[int]chan Msg),
		notifyCh: make(chan struct{}),
		closedCh: make(chan struct{}),
	}
	go b.readLoop()
	return b, nil
}

func (b *Browser) readLoop() {
	reader := bufio.NewReaderSize(b.resR, 1<<16)
	for {
		raw, err := reader.ReadBytes(0)
		if len(raw) > 0 && raw[len(raw)-1] == 0 {
			raw = raw[:len(raw)-1]
		}
		if len(raw) > 0 {
			var m Msg
			if uErr := json.Unmarshal(raw, &m); uErr == nil {
				b.mu.Lock()
				if m.ID != nil {
					if ch, ok := b.pending[*m.ID]; ok {
						delete(b.pending, *m.ID)
						ch <- m
					}
				} else {
					b.events = append(b.events, m)
					close(b.notifyCh)
					b.notifyCh = make(chan struct{})
				}
				b.mu.Unlock()
			}
		}
		if err != nil {
			b.mu.Lock()
			if !b.closed {
				b.closed = true
				close(b.closedCh)
				close(b.notifyCh)
			}
			b.mu.Unlock()
			return
		}
	}
}

// Send runs a command, in a session (a page or a frame) or for the whole browser (""), and returns its result.
func (b *Browser) Send(method string, params map[string]any, session string, timeout time.Duration) (json.RawMessage, error) {
	if params == nil {
		params = map[string]any{}
	}
	replyCh := make(chan Msg, 1)

	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil, fmt.Errorf("%s: no reply", method)
	}
	b.nextID++
	mid := b.nextID
	b.pending[mid] = replyCh
	b.mu.Unlock()

	payload := map[string]any{
		"id":     mid,
		"method": method,
		"params": params,
	}
	if session != "" {
		payload["sessionId"] = session
	}
	data, err := json.Marshal(payload)
	if err != nil {
		b.removePending(mid)
		return nil, fmt.Errorf("%s: marshal: %w", method, err)
	}
	data = append(data, 0)

	b.writeMu.Lock()
	_, wErr := b.cmdW.Write(data)
	b.writeMu.Unlock()
	if wErr != nil {
		b.removePending(mid)
		return nil, fmt.Errorf("%s: write: %w", method, wErr)
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case m := <-replyCh:
		if m.Error != nil {
			return nil, fmt.Errorf("%s: %s", method, m.Error.Message)
		}
		if len(m.Result) == 0 {
			return json.RawMessage("{}"), nil
		}
		return m.Result, nil
	case <-b.closedCh:
		b.removePending(mid)
		return nil, fmt.Errorf("%s: no reply", method)
	case <-timer.C:
		b.removePending(mid)
		return nil, fmt.Errorf("%s: no reply", method)
	}
}

func (b *Browser) removePending(id int) {
	b.mu.Lock()
	delete(b.pending, id)
	b.mu.Unlock()
}

// Mark is the number of events seen so far: pass it to WaitEvent to look only at later ones.
func (b *Browser) Mark() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.events)
}

// Events returns the events of a session seen so far, the oldest first.
func (b *Browser) Events(session string) []Msg {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []Msg
	for _, m := range b.events {
		if m.SessionID == session {
			out = append(out, m)
		}
	}
	return out
}

// WaitEvent returns the first event after the mark since for which pred is true, or nil when none comes in time.
func (b *Browser) WaitEvent(pred func(Msg) bool, timeout time.Duration, since int) *Msg {
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	for {
		b.mu.Lock()
		for i := since; i < len(b.events); i++ {
			if pred(b.events[i]) {
				m := b.events[i]
				b.mu.Unlock()
				return &m
			}
		}
		since = len(b.events)
		if b.closed {
			b.mu.Unlock()
			return nil
		}
		ch := b.notifyCh
		b.mu.Unlock()

		select {
		case <-ch:
		case <-timer.C:
			return nil
		}
	}
}

// Close ends the browser.
func (b *Browser) Close() {
	_, _ = b.Send("Browser.close", nil, "", 5*time.Second)
	done := make(chan struct{})
	go func() {
		_ = b.cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		if b.cmd.Process != nil {
			_ = b.cmd.Process.Kill()
		}
		<-done
	}
	_ = b.cmdW.Close()
	_ = b.resR.Close()
}
