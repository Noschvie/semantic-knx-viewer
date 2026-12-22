// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package structure

import (
	"context"
	"sync"
	"time"
)

// TreeSnapshot is the location tree as the latest build delivered it.
type TreeSnapshot struct {
	// Locations is the state of the list the tree is built from. Without
	// items (Pending, or a failed first read) there is no tree.
	Locations Snapshot[Entry]
	// Tree is nil until the first build has finished. It may be older than
	// Locations while a new build runs (Building).
	Tree *Tree
	// Building is true while the relations are being read.
	Building bool
	// Built is when the tree was finished.
	Built time.Time
}

// treeCache holds the tree for all sessions: one build per cache period of
// the location list, however many sessions look at it (single-flight). The
// build runs detached from the requests that trigger it.
type treeCache struct {
	src       Source
	locations *Set[Entry]

	mu   sync.Mutex
	tree *Tree
	key  treeKey
	at   time.Time
	cur  *treeRun
}

// treeKey identifies the list a tree was built from.
type treeKey struct {
	fetched  time.Time
	complete bool
}

type treeRun struct{ done chan struct{} }

func newTreeCache(src Source, locations *Set[Entry]) *treeCache {
	return &treeCache{src: src, locations: locations}
}

// LocationTree returns the tree of the locations, building it first when the
// list changed since the last build. A tree whose reads failed is built again
// after a short pause; the reads that succeeded are not repeated. With force
// the pause is shorter, and the list is read again as Locations does.
func (s *Service) LocationTree(ctx context.Context, force bool) TreeSnapshot {
	snap := s.locations.Snapshot(ctx, force)
	if len(snap.Items) == 0 {
		return TreeSnapshot{Locations: snap}
	}
	return s.tree.snapshot(ctx, snap, force)
}

func (c *treeCache) snapshot(ctx context.Context, snap Snapshot[Entry], force bool) TreeSnapshot {
	key := treeKey{fetched: snap.Fetched, complete: snap.Complete}
	c.mu.Lock()
	if c.cur == nil && c.due(key, force) {
		var prev *Tree
		if c.key == key {
			prev = c.tree
		}
		run := &treeRun{done: make(chan struct{})}
		c.cur = run
		go c.build(run, snap, key, prev)
	}
	var wait <-chan struct{}
	var grace <-chan time.Time
	if c.cur != nil {
		wait = c.cur.done
		if c.tree != nil {
			timer := time.NewTimer(refreshGrace)
			defer timer.Stop()
			grace = timer.C
		}
	}
	c.mu.Unlock()

	if wait != nil {
		select {
		case <-wait:
		case <-grace:
		case <-ctx.Done():
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	return TreeSnapshot{Locations: snap, Tree: c.tree, Building: c.cur != nil, Built: c.at}
}

// due is called with c.mu held.
func (c *treeCache) due(key treeKey, force bool) bool {
	switch {
	case c.tree == nil || c.key != key:
		return true
	case !c.tree.Retryable():
		return false
	}
	wait := c.locations.errTTL
	if force {
		wait = c.locations.minForceErr
	}
	return c.locations.now().Sub(c.at) >= wait
}

func (c *treeCache) build(run *treeRun, snap Snapshot[Entry], key treeKey, prev *Tree) {
	ctx, cancel := context.WithTimeout(context.Background(), scanTimeout)
	tree := buildTree(ctx, c.src, snap.Items, snap.Complete, prev)
	cancel()

	c.mu.Lock()
	c.tree, c.key, c.at, c.cur = tree, key, c.locations.now(), nil
	c.mu.Unlock()
	close(run.done)
}
