package host

import "time"

// SetApprovalWait shortens how long a question waits for its answer.
func (s *Server) SetApprovalWait(d time.Duration) { s.approvalWait = d }

// SetLANCheck stands in for onLAN: tests only ever connect from this computer.
func (s *Server) SetLANCheck(f func(remote string) bool) { s.lanCheck = f }
