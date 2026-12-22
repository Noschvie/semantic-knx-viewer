// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package structure

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
	"github.com/noschvie/semantic-knx-viewer/internal/gateway/gatewaytest"
)

func nodesNamed(t *Tree, name string) []*Node {
	var out []*Node
	for _, n := range t.byID {
		if n.Name() == name {
			out = append(out, n)
		}
	}
	return out
}

func names(nodes []*Node) []string {
	var out []string
	for _, n := range nodes {
		out = append(out, n.Name())
	}
	return out
}

func sameList(a, b []string) bool { return strings.Join(a, "|") == strings.Join(b, "|") }

func TestLocationKindComesFromTheType(t *testing.T) {
	for _, tt := range []struct {
		meta string
		want string
	}{
		{`{"@type":["knx:room"]}`, "room"},
		{`{"@type":"knx:Floor"}`, "floor"},
		{`{"@type":["knx:location","knx:building"]}`, "building"},
		{`{"@type":["knx:device"]}`, ""},
		{`{}`, ""},
	} {
		e := decodeEntry(gateway.Resource{ID: "a", Attributes: json.RawMessage(`{"title":"X"}`), Meta: json.RawMessage(tt.meta)})
		if e.Kind != tt.want {
			t.Errorf("%s: kind = %q, want %q", tt.meta, e.Kind, tt.want)
		}
	}
}

func TestLocationTreeFollowsTheHierarchy(t *testing.T) {
	gw := gatewaytest.New(t)
	s, clk := newService(t, gw)

	snap := s.LocationTree(ctx(t), false)
	tree := snap.Tree
	if tree == nil || snap.Building {
		t.Fatalf("snapshot = %+v", snap)
	}
	if !tree.Trusted || tree.Incomplete() || tree.Retryable() || tree.Count != 9 {
		t.Errorf("tree = %+v", tree)
	}
	if got := names(tree.Roots); !sameList(got, []string{"Haus"}) {
		t.Fatalf("roots = %v", got)
	}
	house := tree.Roots[0]
	if got := names(house.Children); !sameList(got, []string{"Erdgeschoss", "Obergeschoss"}) {
		t.Errorf("children of the building = %v", got)
	}
	if house.Kind != "building" || house.Children[0].Kind != "floor" {
		t.Errorf("kinds = %q, %q", house.Kind, house.Children[0].Kind)
	}

	baths := nodesNamed(tree, "Bad")
	if len(baths) != 2 {
		t.Fatalf("baths = %d", len(baths))
	}
	parents := map[string]bool{}
	for _, b := range baths {
		if !b.SameName || b.Depth != 2 || b.Kind != "room" {
			t.Errorf("bath = %+v", b.Entry)
		}
		if got := names(b.Path()); len(got) != 3 || got[0] != "Haus" || got[2] != "Bad" {
			t.Errorf("path = %v", got)
		}
		parents[b.Parent.Name()] = true
	}
	if !parents["Erdgeschoss"] || !parents["Obergeschoss"] {
		t.Errorf("the baths are below %v", parents)
	}
	if n := nodesNamed(tree, "Flur")[0]; n.SameName {
		t.Error("a unique name is marked as shared")
	}

	// One build per cache period: another look reads nothing.
	for _, n := range tree.byID {
		route := "GET /api/v2/locations/" + n.ID + "/childlocations"
		if c := gw.Count(route); c != 1 {
			t.Fatalf("%s read %d times", n.Name(), c)
		}
		if gw.Count("GET /api/v2/locations/"+n.ID+"/parentlocation") != 0 {
			t.Fatalf("%s: the parent was asked although the children were read", n.Name())
		}
	}
	if again := s.LocationTree(ctx(t), false); again.Tree != tree {
		t.Error("the tree was built again within the cache period")
	}

	clk.advance(2 * s.locations.ttl)
	if next := s.LocationTree(ctx(t), false); next.Tree == tree || next.Tree.Count != 9 {
		t.Error("the tree was not rebuilt for the new list")
	}
}

func TestFailedChildrenFallBackToTheParent(t *testing.T) {
	gw := gatewaytest.New(t)
	s, clk := newService(t, gw)
	ground := nodesNamed(s.LocationTree(ctx(t), false).Tree, "Erdgeschoss")[0]
	clk.advance(2 * s.locations.ttl)

	route := "GET /api/v2/locations/" + ground.ID + "/childlocations"
	gw.Always(route, gatewaytest.Respond(503))
	tree := s.LocationTree(ctx(t), false).Tree
	if tree.FailedChildren != 1 || tree.FailedParents != 0 || !tree.Retryable() || !tree.Incomplete() || tree.Trusted {
		t.Fatalf("tree = %+v", tree)
	}
	g := tree.Find(ground.ID)
	if !g.ChildrenFailed || len(g.Children) != 3 {
		t.Errorf("ground floor = %+v", g)
	}
	// The rooms of the ground floor are nobody's child now; the gateway
	// says where they belong.
	wohnen := nodesNamed(tree, "Wohnen")[0]
	if wohnen.Parent == nil || wohnen.Parent.ID != ground.ID || len(tree.Unknown) != 0 {
		t.Errorf("Wohnen is below %v, unknown = %v", wohnen.Parent, names(tree.Unknown))
	}
	if got := names(tree.Roots); !sameList(got, []string{"Haus"}) {
		t.Errorf("roots = %v", got)
	}

	// Within the pause nothing is read; afterwards only the failed read is
	// repeated.
	gw.Reset()
	if s.LocationTree(ctx(t), false).Tree != tree {
		t.Error("rebuilt before the pause was over")
	}
	clk.advance(errTTL)
	healed := s.LocationTree(ctx(t), false).Tree
	if healed == tree || healed.Retryable() || healed.Incomplete() {
		t.Fatalf("healed = %+v", healed)
	}
	// three builds read the ground floor: the first, the failed one, the retry
	if n := gw.Count(route); n != 3 {
		t.Errorf("the ground floor was read %d times, want 3", n)
	}
	other := "GET /api/v2/locations/" + healed.Roots[0].ID + "/childlocations"
	if n := gw.Count(other); n != 2 {
		t.Errorf("a read that succeeded was repeated by the retry: %d reads, want 2", n)
	}
	if got := names(healed.Find(ground.ID).Children); !sameList(got, []string{"Bad", "Küche", "Wohnen"}) {
		t.Errorf("children after the retry = %v", got)
	}
}

func TestUnknownPositionWhenNothingCanBeRead(t *testing.T) {
	gw := gatewaytest.New(t)
	s, clk := newService(t, gw)
	first := s.LocationTree(ctx(t), false).Tree
	ground := nodesNamed(first, "Erdgeschoss")[0]
	wohnen := nodesNamed(first, "Wohnen")[0]
	clk.advance(2 * s.locations.ttl)

	gw.Always("GET /api/v2/locations/"+ground.ID+"/childlocations", gatewaytest.Respond(503))
	gw.Always("GET /api/v2/locations/"+wohnen.ID+"/parentlocation", gatewaytest.Respond(503))
	tree := s.LocationTree(ctx(t), false).Tree
	if tree.FailedParents != 1 || len(tree.Unknown) != 1 || tree.Unknown[0].Name() != "Wohnen" {
		t.Fatalf("failed parents = %d, unknown = %v", tree.FailedParents, names(tree.Unknown))
	}
	if !tree.Incomplete() || !tree.Retryable() {
		t.Error("the tree should be incomplete and retryable")
	}
	if tree.Find(wohnen.ID).Parent != nil {
		t.Error("an unknown position has no parent")
	}
}

// graphSource serves a location graph, to test shapes the gateway fake does
// not produce.
type graphSource struct {
	mu    sync.Mutex
	kids  map[string][]string
	ups   map[string]string
	count map[string]int
}

func (g *graphSource) EachPage(_ context.Context, path string, _ url.Values, _ int, fn func(*gateway.Collection) error) error {
	g.mu.Lock()
	g.count[path]++
	g.mu.Unlock()
	parts := strings.Split(strings.Trim(path, "/"), "/")
	col := &gateway.Collection{}
	for _, id := range g.kids[parts[1]] {
		col.Data = append(col.Data, gateway.Resource{ID: id, Attributes: json.RawMessage(`{"title":"` + id + `"}`)})
	}
	col.Page = &gateway.CollectionMeta{Size: 1000, Total: len(col.Data)}
	return fn(col)
}

func (g *graphSource) GetResource(context.Context, string, url.Values) (*gateway.Document, error) {
	return nil, errors.New("not used")
}

func (g *graphSource) GetJSON(_ context.Context, path string, _ url.Values, out any) error {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	body := `{"data":null}`
	if p := g.ups[parts[1]]; p != "" {
		body = `{"data":{"id":"` + p + `","type":"location"}}`
	}
	return json.Unmarshal([]byte(body), out)
}

func entries(ids ...string) []Entry {
	var out []Entry
	for _, id := range ids {
		out = append(out, decodeEntry(gateway.Resource{ID: id, Attributes: json.RawMessage(`{"title":"` + id + `"}`)}))
	}
	return out
}

func TestTreePlacesEveryLocationOnce(t *testing.T) {
	// b is claimed by a and by c; d and e point at each other.
	src := &graphSource{
		kids:  map[string][]string{"a": {"b", "a", "ghost"}, "c": {"b"}, "d": {"e"}, "e": {"d"}},
		count: map[string]int{},
	}
	tree := buildTree(context.Background(), src, entries("a", "b", "c", "d", "e"), true, nil)

	if got := names(tree.Roots); !sameList(got, []string{"a", "c"}) {
		t.Errorf("roots = %v", got)
	}
	if got := names(tree.Roots[0].Children); !sameList(got, []string{"b"}) || len(tree.Roots[1].Children) != 0 {
		t.Errorf("b must appear once, below a: %v / %v", got, names(tree.Roots[1].Children))
	}
	if got := names(tree.Unknown); !sameList(got, []string{"d"}) || !sameList(names(tree.Unknown[0].Children), []string{"e"}) {
		t.Errorf("the cycle is listed once: %v", got)
	}
	if tree.Count != 5 || !tree.Mismatch || !tree.Incomplete() || tree.Retryable() {
		t.Errorf("tree = %+v", tree)
	}
	placed := 0
	var walk func(ns []*Node)
	walk = func(ns []*Node) {
		for _, n := range ns {
			placed++
			walk(n.Children)
		}
	}
	walk(tree.Roots)
	walk(tree.Unknown)
	if placed != 5 {
		t.Errorf("%d nodes in the tree, want 5", placed)
	}
}

func TestPartialListIsNotTrusted(t *testing.T) {
	src := &graphSource{kids: map[string][]string{"a": {"b"}}, ups: map[string]string{"c": "a"}, count: map[string]int{}}
	tree := buildTree(context.Background(), src, entries("a", "b", "c"), false, nil)
	if tree.Trusted || !tree.Incomplete() {
		t.Error("a partial list must not be trusted")
	}
	if got := names(tree.Roots); !sameList(got, []string{"a"}) {
		t.Errorf("roots = %v", got)
	}
	if got := names(tree.Find("a").Children); !sameList(got, []string{"b", "c"}) {
		t.Errorf("children = %v", got)
	}
}

func TestBuildGivesUpAfterManyFailures(t *testing.T) {
	var ids []string
	for i := 0; i < 40; i++ {
		ids = append(ids, string(rune('A'+i%26))+string(rune('a'+i/26)))
	}
	calls := 0
	var mu sync.Mutex
	errs := parallel(context.Background(), len(ids), func(int) error {
		mu.Lock()
		calls++
		mu.Unlock()
		return errors.New("down")
	})
	for i, err := range errs {
		if err == nil {
			t.Fatalf("item %d has no error", i)
		}
	}
	if calls >= len(ids) {
		t.Errorf("%d calls for %d items: the build did not stop", calls, len(ids))
	}
}

func TestTreeSearchKeepsTheAncestors(t *testing.T) {
	gw := gatewaytest.New(t)
	s, _ := newService(t, gw)
	tree := s.LocationTree(ctx(t), false).Tree

	res := tree.Search("  BAD ")
	if res.Matches != 2 || res.Query != "BAD" {
		t.Fatalf("search = %+v", res)
	}
	for _, name := range []string{"Haus", "Erdgeschoss", "Obergeschoss"} {
		if n := nodesNamed(tree, name)[0]; !res.Show[n.ID] || res.Hit[n.ID] {
			t.Errorf("%s: show = %v, hit = %v", name, res.Show[n.ID], res.Hit[n.ID])
		}
	}
	if n := nodesNamed(tree, "Flur")[0]; res.Show[n.ID] {
		t.Error("a location that does not match is shown")
	}
	if none := tree.Search("zzz"); none.Matches != 0 || none.Show == nil {
		t.Errorf("search = %+v", none)
	}
	if all := tree.Search(" "); all.Show != nil || all.Matches != 0 {
		t.Errorf("an empty query filters: %+v", all)
	}
	byID := tree.Search(strings.ToUpper(nodesNamed(tree, "Flur")[0].ID))
	if byID.Matches != 1 {
		t.Errorf("search by ID found %d", byID.Matches)
	}
}

func TestLocationDetailReads(t *testing.T) {
	gw := gatewaytest.New(t)
	s, _ := newService(t, gw)
	ground := nodesNamed(s.LocationTree(ctx(t), false).Tree, "Erdgeschoss")[0]

	e, err := s.Location(ctx(t), ground.ID)
	if err != nil || e.Name() != "Erdgeschoss" || e.Kind != "floor" {
		t.Fatalf("location = %+v, %v", e, err)
	}
	children, err := s.ChildLocations(ctx(t), ground.ID)
	if err != nil || len(children) != 3 {
		t.Fatalf("children = %v, %v", names(toNodes(children)), err)
	}
	before := gw.Count("GET /api/v2/locations/" + ground.ID)
	if _, err := s.Location(ctx(t), ground.ID); err != nil || gw.Count("GET /api/v2/locations/"+ground.ID) != before+1 {
		t.Error("the detail read must not be cached")
	}

	_, err = s.Location(ctx(t), "nope")
	var ge *gateway.Error
	if !errors.As(err, &ge) || ge.Kind != gateway.KindNotFound {
		t.Errorf("unknown location: %v", err)
	}
	if _, err := s.ChildLocations(ctx(t), ""); err == nil {
		t.Error("an empty ID was accepted")
	}
	if _, err := New(nil, Config{}).Location(ctx(t), "a"); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("without gateway: %v", err)
	}
}

func toNodes(es []Entry) []*Node {
	var out []*Node
	for _, e := range es {
		out = append(out, &Node{Entry: e})
	}
	return out
}

func TestParentOfARootIsNullAndMissingRouteIsAnError(t *testing.T) {
	gw := gatewaytest.New(t)
	s, _ := newService(t, gw)
	house := s.LocationTree(ctx(t), false).Tree.Roots[0]

	p, err := readParent(ctx(t), s.src, house.ID)
	if p != nil || err != nil {
		t.Errorf("building parent = %v, %v", p, err)
	}
	flur := nodesNamed(s.LocationTree(ctx(t), false).Tree, "Flur")[0]
	if p, err := readParent(ctx(t), s.src, flur.ID); err != nil || p == nil || p.Name() != "Obergeschoss" {
		t.Errorf("parent = %v, %v", p, err)
	}
	if _, err := readParent(ctx(t), s.src, "nope"); err == nil {
		t.Error("a 404 must not read as 'no parent'")
	}
}

func TestLocationTreeWithoutLocations(t *testing.T) {
	gw := gatewaytest.New(t)
	gw.Always("GET /api/v2/locations", gatewaytest.Respond(503))
	s, _ := newService(t, gw)
	snap := s.LocationTree(ctx(t), false)
	if snap.Tree != nil || snap.Locations.Err == nil {
		t.Errorf("snapshot = %+v", snap)
	}
}
