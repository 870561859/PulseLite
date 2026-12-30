package stress

import "time"

// Snapshot is a read-only view of one run. ActiveAt is zero during preparation.
// Memory and traffic counters are in bytes. Checked can span multiple sweeps.
type Snapshot struct {
	ActiveAt                            time.Time
	Bound, Working                      int32
	Touched, Written, Verified, Checked uint64
	Dispatch, Sent, Received            uint64
}

func (s *Session) StartedAt() time.Time { return s.started }
func (s *Session) Done() <-chan error   { return s.done }
func (s *Session) Stop()                { s.stop() }

func (s *Session) Snapshot() Snapshot {
	var at time.Time
	if t := s.active.Load(); t != nil {
		at = *t
	}
	return Snapshot{
		ActiveAt: at, Bound: s.pinned.Load(), Working: s.reportedThreads(),
		Written: s.written.Load(), Touched: s.touched.Load(), Checked: s.checked.Load(), Verified: s.verified.Load(),
		Dispatch: s.dispatch.Load(), Sent: s.traffic.Sent.Load(), Received: s.traffic.Received.Load(),
	}
}
