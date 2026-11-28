package canvas

import (
	"sort"
	"strings"
)

// The window tree (window-tree, 2026-11-26): who each window belongs to.
//
// Bob, 2026-11-26: "a coordinator spawns its orchestrators as children, the
// orchestrators spawn their works and other windows as children, this nested
// hierarchy is represented in the side bar". A window declares its parent with the
// window option @tw-parent (a window ID). A window with no usable @tw-parent but an
// @tw-origin chain belongs to the chain's root: ai-kit's orchestrate skill tags the
// first row window with the orchestrator and each later one with the window before
// it, so rows from older skill texts still nest under their orchestrator. Since ai-kit
// 09781e4 (2026-11-27) the coordinate and orchestrate skills also set @tw-parent on
// every window they spawn (orchestrators under the coordinator, row windows under
// their orchestrator), which is what nests a coordinated run. The chain walk stops at
// a window that declares a parent, so a window tagged with only @tw-origin after a
// parented one nests under that one.
// A window has one parent, so families nest and never overlap.
//
// A window can also say it has none: @tw-parent set to the word none (parentNone) makes it
// top-level whatever its @tw-origin chain says, and a chain that reaches it stops there, as
// at any window that declares a parent. Without it a window could never be declared
// top-level: unsetting @tw-parent hands it back to its chain root (window-tree review M1,
// 2026-11-26). The sidebar's drag to the foot writes it (sidebar-drag-and-drop). Any other
// value that names no usable window still falls back, as below.
//
// The tree is one value, built once per read of the listing (refreshStatuses makes
// it, each compose and each reconcile) and read by every reader: the sidebar's rows,
// watching (a parent's state includes its descendants) and title shortening (a title
// shortens against its parent). Nothing else walks @tw-origin, except placement,
// which reads it one step (beside the window before it is what a row wants).
//
// A parent that names a window that is gone, off the map, not a window ID or the
// window itself is not usable: the window falls back to its origin root, else to the
// top level. A cycle is broken, never walked: see buildTree.

// parentNone is the @tw-parent value that declares a window top-level: the map's write
// when a row is dropped on the sidebar's foot, and a value any program may write.
const parentNone = "none"

// declaresTopLevel says a window's @tw-parent option is parentNone.
func declaresTopLevel(value string) bool { return strings.TrimSpace(value) == parentNone }

// tree is the parent of each mapped window and the children of each.
type tree struct {
	parent map[string]*Tile   // window ID to its parent; absent for a top-level window
	kids   map[string][]*Tile // window ID to its children, by window index
	tops   []*Tile            // the windows with no parent, by window index
}

// family is the tree as the latest read of the listing left it, made now if no read
// has yet.
func (m *Model) family() *tree {
	if m.tree == nil {
		m.tree = m.buildTree()
	}
	return m.tree
}

// buildTree makes the tree from the mapped windows' @tw-parent and @tw-origin.
//
//  1. Each window's parent is its declared @tw-parent when that names another mapped
//     window; none when it declares parentNone; else the root of its @tw-origin chain (the walk is bounded by the number
//     of windows, and a chain that never ends has no root, and it stops at a window
//     that declares a parent of its own: that window heads its own row), else none.
//  2. A cycle (a declared loop, or a declared parent whose own origin chain leads back)
//     is broken before anything walks the result: the members whose link came from an
//     origin chain become top-level, which keeps what a window declared; a loop of
//     declared links falls back to each member's origin root. This repeats until none
//     is left, and the bound on that is the number of windows, so nothing here can
//     hang or recurse without end.
func (m *Model) buildTree() *tree {
	nodes := m.mappedTiles()
	by := make(map[string]*Tile, len(nodes))
	for _, t := range nodes {
		by[t.ID] = t
	}
	named := func(value, self string) *Tile {
		if o := strings.TrimSpace(value); o != self && id(o, '@') {
			return by[o]
		}
		return nil
	}
	originRoot := func(t *Tile) *Tile {
		cur := t
		for range len(nodes) + 1 {
			if cur != t && (named(cur.parent, cur.ID) != nil || declaresTopLevel(cur.parent)) {
				return cur // a window that declares its parent, or none, heads its own row (a C-made orchestrator)
			}
			next := named(cur.origin, cur.ID)
			if next == nil {
				if cur == t {
					return nil
				}
				return cur
			}
			cur = next
		}
		return nil // the chain loops: it has no root
	}
	parent := make(map[*Tile]*Tile, len(nodes))
	declared := make(map[*Tile]bool, len(nodes)) // whether the link is an @tw-parent
	for _, t := range nodes {
		if declaresTopLevel(t.parent) {
			continue // declared top-level: its origin chain is not consulted
		}
		if p := named(t.parent, t.ID); p != nil {
			parent[t], declared[t] = p, true
		} else if p := originRoot(t); p != nil {
			parent[t] = p
		}
	}
	for range 2*len(nodes) + 2 {
		loops := cycles(nodes, parent)
		if len(loops) == 0 {
			break
		}
		fallback := false
		for _, t := range loops {
			if !declared[t] {
				delete(parent, t)
				fallback = true
			}
		}
		if fallback {
			continue
		}
		for _, t := range loops {
			delete(parent, t)
			declared[t] = false
			if p := originRoot(t); p != nil {
				parent[t] = p
			}
		}
	}
	for _, t := range cycles(nodes, parent) { // out of bound: cut what is left
		delete(parent, t)
	}
	f := &tree{parent: map[string]*Tile{}, kids: map[string][]*Tile{}}
	byIndex := func(s []*Tile) {
		sort.SliceStable(s, func(i, j int) bool { return s[i].WindowIndex < s[j].WindowIndex })
	}
	for _, t := range nodes {
		if p := parent[t]; p != nil {
			f.parent[t.ID] = p
			f.kids[p.ID] = append(f.kids[p.ID], t)
		} else {
			f.tops = append(f.tops, t)
		}
	}
	byIndex(f.tops)
	for _, k := range f.kids {
		byIndex(k)
	}
	return f
}

// cycles lists the windows that lie on a loop of parent links.
func cycles(nodes []*Tile, parent map[*Tile]*Tile) []*Tile {
	var out []*Tile
	for _, t := range nodes {
		cur := t
		for range len(nodes) {
			cur = parent[cur]
			if cur == nil {
				break
			}
			if cur == t {
				out = append(out, t)
				break
			}
		}
	}
	return out
}

// parentOf is t's parent, or nil for a top-level window.
func (f *tree) parentOf(t *Tile) *Tile { return f.parent[t.ID] }

// children are t's children, by window index.
func (f *tree) children(t *Tile) []*Tile { return f.kids[t.ID] }

// walk visits the windows depth first, top-level windows and siblings in window-index order
// (Bob's decision 20): the one order the sidebar's rows, the steps of n and p and a family's
// listing all read. visit says whether to go on into the window's children.
func (f *tree) walk(visit func(t *Tile, depth int) (descend bool)) {
	var in func(t *Tile, depth int)
	in = func(t *Tile, depth int) {
		if !visit(t, depth) {
			return
		}
		for _, c := range f.kids[t.ID] {
			in(c, depth+1)
		}
	}
	for _, t := range f.tops {
		in(t, 0)
	}
}

// treeOrder lists the windows in the walk's order, leaving out the families the sidebar has
// folded away when skipFolded.
func (m *Model) treeOrder(skipFolded bool) []*Tile {
	var out []*Tile
	m.family().walk(func(t *Tile, _ int) bool {
		out = append(out, t)
		return !(skipFolded && m.sidebar.folded[t.ID])
	})
	return out
}

// descendants are every window under t, depth first, siblings by window index. The
// tree has no cycle, so the walk ends.
func (f *tree) descendants(t *Tile) []*Tile {
	var out []*Tile
	var walk func(*Tile)
	walk = func(p *Tile) {
		for _, c := range f.kids[p.ID] {
			out = append(out, c)
			walk(c)
		}
	}
	walk(t)
	return out
}

// ancestors are t's parent, its parent's parent and so on up to a top-level window.
func (f *tree) ancestors(t *Tile) []*Tile {
	var out []*Tile
	for p := f.parent[t.ID]; p != nil && len(out) <= len(f.parent); p = f.parent[p.ID] {
		out = append(out, p)
	}
	return out
}
