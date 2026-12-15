package session

import (
	"testing"

	"catdb/internal/dbdriver"
)

type closeConn struct {
	dbdriver.Connection
	closed bool
}

func (c *closeConn) Close() error {
	c.closed = true
	return nil
}

func TestCloseNotifiesOnChange(t *testing.T) {
	conn := &closeConn{}
	m := &Manager{active: map[string]dbdriver.Connection{"1": conn}}
	calls := 0
	m.SetOnChange(func() { calls++ })

	if err := m.Close("1"); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if !conn.closed || calls != 1 {
		t.Fatalf("close: closed=%v calls=%d", conn.closed, calls)
	}
	if err := m.Close("1"); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if calls != 1 {
		t.Fatalf("closing an absent connection notified %d times", calls)
	}
}
