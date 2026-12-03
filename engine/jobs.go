// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"time"
)

type jobs struct {
	mu      sync.Mutex
	pending map[string]bool
	queue   chan command
}

func newJobs() *jobs { return &jobs{pending: make(map[string]bool), queue: make(chan command, 8)} }
func jobID(c command) string {
	if c.Op == "editGroup" {
		return c.Op + "#" + c.Chat + "#" + c.Kind + "#" + c.Body
	}
	return c.Op + "#" + c.Chat + "#" + strconv.FormatInt(c.ID, 10)
}
func (j *jobs) put(c command) error {
	key := jobID(c)
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.pending[key] {
		return nil
	}
	select {
	case j.queue <- c:
		j.pending[key] = true
		return nil
	default:
		return errors.New("busy")
	}
}
func (e *engine) work() {
	for c := range e.jobs.queue {
		var err error
		switch c.Op {
		case "media":
			err = e.media(c)
		case "editGroup":
			err = e.editGroup(c)
		case "sync":
			if e.connected.Load() {
				deadline, cancel := context.WithTimeout(ctx, 45*time.Second)
				err = e.client.SendContactSyncRequest(deadline)
				cancel()
			} else {
				err = errors.New("offline")
			}
		}
		e.jobs.mu.Lock()
		delete(e.jobs.pending, jobID(c))
		e.jobs.mu.Unlock()
		if err != nil && c.Op == "media" {
			emit("mediaError", object{"chat": c.Chat, "id": c.ID, "photo": c.Kind == "photo"})
		} else if err != nil {
			emit("error", object{"text": "Operation unavailable"})
		}
	}
}
