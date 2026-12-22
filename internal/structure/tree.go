// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package structure

import (
	"context"
	"sort"
	"strings"
	"sync"
)

const (
	// treeWorkers is how many relation requests of one build run at a time.
	treeWorkers = 4
	// maxTreeFailures stops a build that meets a gateway which does not
	// answer: after this many failed reads the rest is not asked.
	maxTreeFailures = 5
	// maxTreeDepth bounds the depth a build follows; deeper locations are
	// listed as having no known position.
	maxTreeDepth = 100
)

// Node is a location in the tree.
type Node struct {
	Entry
	Parent   *Node
	Children []*Node
	// ChildrenFailed means the children of this location could not be read,
	// so the list above may be incomplete.
	ChildrenFailed bool
	Depth          int
	// SameName means another location has the same name.
	SameName bool
}

// Path is the locations from the root down to this one.
func (n *Node) Path() []*Node {
	var path []*Node
	for p := n; p != nil; p = p.Parent {
		path = append(path, p)
	}
	for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
		path[i], path[j] = path[j], path[i]
	}
	return path
}

// Tree is the spatial structure built from the locations of the gateway
// (spec 3.9). It is never changed after the build, so sessions share it.
type Tree struct {
	// Roots are the locations that are nobody's child (see Trusted).
	Roots []*Node
	// Unknown are the locations whose position could not be determined: their
	// parent could not be read, or they are part of a cycle. Each comes with
	// its own subtree.
	Unknown []*Node
	// Count is the number of locations in the tree.
	Count int
	// FailedChildren and FailedParents count the reads that failed.
	FailedChildren, FailedParents int
	// Mismatch means the relations named a location the list does not have,
	// which happens when the set changed while it was read.
	Mismatch bool
	// Trusted means the list was complete and every children read succeeded,
	// so a location that is nobody's child is a root without further proof.
	Trusted bool

	byID map[string]*Node
	// kids and ups keep the reads that succeeded, so a rebuild repeats only
	// the failed ones.
	kids map[string]kidsRead
	ups  map[string]upRead
}

type kidsRead struct {
	ids []string
	err error
}

type upRead struct {
	parent string
	err    error
}

// Find returns the node of a location, or nil.
func (t *Tree) Find(id string) *Node { return t.byID[id] }

// Incomplete reports that something is possibly missing or misplaced: a read
// failed, a position is unknown, or the list itself is partial.
func (t *Tree) Incomplete() bool {
	return !t.Trusted || t.FailedParents > 0 || len(t.Unknown) > 0 || t.Mismatch
}

// Retryable reports that reading again can improve the tree.
func (t *Tree) Retryable() bool { return t.FailedChildren > 0 || t.FailedParents > 0 }

// buildTree reads the relations of the locations and places every location
// once. complete says whether the list holds all locations the gateway has.
// prev, if not nil, belongs to the same list: its successful reads are kept.
func buildTree(ctx context.Context, src Source, entries []Entry, complete bool, prev *Tree) *Tree {
	t := &Tree{byID: make(map[string]*Node, len(entries)), kids: map[string]kidsRead{}, ups: map[string]upRead{}}
	// entries are the set of the gateway: sorted, without duplicates
	list := entries
	order := make(map[string]int, len(list))
	for i, e := range list {
		t.byID[e.ID] = &Node{Entry: e}
		order[e.ID] = i
	}
	// the children of every location
	var todo []Entry
	for _, e := range list {
		if r, ok := prev.keptKids(e.ID); ok {
			t.kids[e.ID] = r
		} else {
			todo = append(todo, e)
		}
	}
	reads := make([]kidsRead, len(todo))
	errs := parallel(ctx, len(todo), func(i int) error {
		children, err := readChildren(ctx, src, todo[i].ID)
		for _, c := range children {
			reads[i].ids = append(reads[i].ids, c.ID)
		}
		return err
	})
	for i, e := range todo {
		reads[i].err = errs[i]
		t.kids[e.ID] = reads[i]
	}

	adj := map[string][]string{}
	isChild := map[string]bool{}
	for _, e := range list {
		r := t.kids[e.ID]
		if r.err != nil {
			t.FailedChildren++
			t.byID[e.ID].ChildrenFailed = true
			continue
		}
		for _, id := range r.ids {
			if _, known := t.byID[id]; !known {
				t.Mismatch = true
				continue
			}
			if id == e.ID {
				continue
			}
			adj[e.ID] = append(adj[e.ID], id)
			isChild[id] = true
		}
	}
	t.Trusted = complete && t.FailedChildren == 0

	// The locations that are nobody's child: roots when every children read
	// succeeded; otherwise the gateway is asked for each parent.
	var candidates []string
	for _, e := range list {
		if !isChild[e.ID] {
			candidates = append(candidates, e.ID)
		}
	}
	var roots, unknown []string
	if t.Trusted {
		roots = candidates
	} else {
		var ask []string
		for _, id := range candidates {
			if r, ok := prev.keptUp(id); ok {
				t.ups[id] = r
			} else {
				ask = append(ask, id)
			}
		}
		parents := make([]upRead, len(ask))
		errs := parallel(ctx, len(ask), func(i int) error {
			p, err := readParent(ctx, src, ask[i])
			if p != nil {
				parents[i].parent = p.ID
			}
			return err
		})
		for i, id := range ask {
			parents[i].err = errs[i]
			t.ups[id] = parents[i]
		}
		for _, id := range candidates {
			r := t.ups[id]
			switch {
			case r.err != nil:
				t.FailedParents++
				unknown = append(unknown, id)
			case r.parent == "":
				roots = append(roots, id)
			case t.byID[r.parent] == nil || r.parent == id:
				unknown = append(unknown, id)
			default:
				adj[r.parent] = append(adj[r.parent], id)
			}
		}
	}
	for _, ids := range adj {
		sort.SliceStable(ids, func(i, j int) bool { return order[ids[i]] < order[ids[j]] })
	}

	// Place every location once, at its first position; a duplicate or a
	// cycle cannot make the tree infinite.
	placed := map[string]bool{}
	var place func(n, parent *Node, depth int)
	place = func(n, parent *Node, depth int) {
		placed[n.ID] = true
		n.Parent, n.Depth = parent, depth
		if depth >= maxTreeDepth {
			return
		}
		for _, id := range adj[n.ID] {
			if placed[id] {
				continue
			}
			c := t.byID[id]
			n.Children = append(n.Children, c)
			place(c, n, depth+1)
		}
	}
	for _, id := range roots {
		if !placed[id] {
			place(t.byID[id], nil, 0)
			t.Roots = append(t.Roots, t.byID[id])
		}
	}
	for _, id := range unknown {
		if !placed[id] {
			place(t.byID[id], nil, 0)
			t.Unknown = append(t.Unknown, t.byID[id])
		}
	}
	for _, e := range list {
		if !placed[e.ID] {
			place(t.byID[e.ID], nil, 0)
			t.Unknown = append(t.Unknown, t.byID[e.ID])
		}
	}

	names := map[string]int{}
	for _, e := range list {
		names[e.nameLower]++
	}
	for _, e := range list {
		t.byID[e.ID].SameName = names[e.nameLower] > 1
	}
	t.Count = len(list)
	return t
}

func (t *Tree) keptKids(id string) (kidsRead, bool) {
	if t == nil {
		return kidsRead{}, false
	}
	r, ok := t.kids[id]
	return r, ok && r.err == nil
}

func (t *Tree) keptUp(id string) (upRead, bool) {
	if t == nil {
		return upRead{}, false
	}
	r, ok := t.ups[id]
	return r, ok && r.err == nil
}

// parallel runs fn for the indexes 0 to n-1, treeWorkers at a time, and
// returns the error of each. When maxTreeFailures calls failed, or ctx ended,
// the remaining calls are not made and carry the latest error.
func parallel(ctx context.Context, n int, fn func(i int) error) []error {
	errs := make([]error, n)
	var (
		mu     sync.Mutex
		failed int
		last   error
		wg     sync.WaitGroup
	)
	sem := make(chan struct{}, treeWorkers)
	for i := 0; i < n; i++ {
		sem <- struct{}{}
		mu.Lock()
		stop := ctx.Err()
		if stop == nil && failed >= maxTreeFailures {
			stop = last
		}
		mu.Unlock()
		if stop != nil {
			errs[i] = stop
			<-sem
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			if err := fn(i); err != nil {
				errs[i] = err
				mu.Lock()
				failed++
				last = err
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return errs
}

// TreeSearch is the result of a search in the tree.
type TreeSearch struct {
	Query string
	// Hit holds the locations that match; Show those that stay visible: the
	// matches and their ancestors.
	Hit, Show map[string]bool
	Matches   int
}

// Search marks the locations whose name, internal ID or resource ID contains
// query, case-insensitively. An empty query matches nothing and shows all.
func (t *Tree) Search(query string) TreeSearch {
	res := TreeSearch{Query: NormalizeQuery(query)}
	if res.Query == "" {
		return res
	}
	q := strings.ToLower(res.Query)
	res.Hit, res.Show = map[string]bool{}, map[string]bool{}
	for id, n := range t.byID {
		if strings.Contains(n.nameLower, q) || strings.Contains(n.internalLower, q) || strings.Contains(n.idLower, q) {
			res.Hit[id] = true
			for p := n; p != nil; p = p.Parent {
				res.Show[p.ID] = true
			}
		}
	}
	res.Matches = len(res.Hit)
	return res
}
