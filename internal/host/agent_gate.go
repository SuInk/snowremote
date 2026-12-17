package host

import (
	"context"
	"sync"
)

// agentGate holds the agent's tool calls while the person has paused it.
type agentGate struct {
	mu      sync.Mutex
	paused  bool
	resume  chan struct{} // closed when the pause ends; nil while not paused
	waiting int
}

// SetPaused pauses (true) or resumes the agent. It reports whether that changed anything.
func (g *agentGate) SetPaused(p bool) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.paused == p {
		return false
	}
	g.paused = p
	if p {
		g.resume = make(chan struct{})
	} else {
		close(g.resume)
		g.resume = nil
	}
	return true
}

func (g *agentGate) Paused() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.paused
}

// Waiting is how many calls the pause is holding.
func (g *agentGate) Waiting() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.waiting
}

// Wait returns at once while not paused, else when the pause ends or ctx does (its error).
// onHold, when not nil, is called with the number of calls held each time that changes.
func (g *agentGate) Wait(ctx context.Context, onHold func()) error {
	g.mu.Lock()
	if !g.paused {
		g.mu.Unlock()
		return nil
	}
	ch := g.resume
	g.waiting++
	g.mu.Unlock()
	if onHold != nil {
		onHold()
	}
	defer func() {
		g.mu.Lock()
		g.waiting--
		g.mu.Unlock()
		if onHold != nil {
			onHold()
		}
	}()
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
