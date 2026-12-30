package ipc

import (
	"net"
	"sync"
	"time"
)

// idleDeadline owns a connection's silence deadline; an in-flight run clears it.
type idleDeadline struct {
	mu          sync.Mutex
	conn        net.Conn
	now         func() time.Time
	timeout     time.Duration
	runInFlight bool
}

func newIdleDeadline(conn net.Conn) *idleDeadline {
	return &idleDeadline{conn: conn, now: time.Now, timeout: readTimeout}
}

func (d *idleDeadline) armIfIdle() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.runInFlight {
		d.arm()
	}
}

func (d *idleDeadline) beginRequest(longRun bool) {
	if !longRun {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.runInFlight = true
	_ = d.conn.SetReadDeadline(time.Time{})
}

func (d *idleDeadline) endRequest(longRun bool) {
	if !longRun {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.runInFlight = false
	d.arm()
}

func (d *idleDeadline) arm() {
	_ = d.conn.SetReadDeadline(d.now().Add(d.timeout))
}
