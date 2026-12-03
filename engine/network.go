// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"context"
	"sync"
)

// All pending websocket opens share one connectivity transition.
type connectivity struct {
	mu      sync.Mutex
	waiting chan struct{}
}

func (n *connectivity) set(online bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if online && n.waiting != nil {
		close(n.waiting)
		n.waiting = nil
	} else if !online && n.waiting == nil {
		n.waiting = make(chan struct{})
	}
}
func (n *connectivity) wait(c context.Context) error {
	n.mu.Lock()
	wait := n.waiting
	n.mu.Unlock()
	if wait == nil {
		return nil
	}
	select {
	case <-wait:
		return nil
	case <-c.Done():
		return c.Err()
	}
}
