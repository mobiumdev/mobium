package uitree

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The names as Derive gave them before it kept what it had found: slow, and
// what the quick way must agree with.
func plainDerive(n *Node, t *Tree) Locator {
	candidates := []Locator{}
	if n.TestID != "" {
		candidates = append(candidates, Locator{Kind: KindTestID, Value: n.TestID, Exact: true})
	}
	if n.Label != "" {
		candidates = append(candidates, Locator{Kind: KindLabel, Value: n.Label, Exact: true})
	}
	if n.words() != "" {
		candidates = append(candidates, Locator{Kind: KindText, Value: n.words(), Exact: true})
	}
	for _, c := range candidates {
		if len(c.Resolve(t)) == 1 {
			return c
		}
	}
	// Nothing unique on its own — try qualifying by role before giving up on
	// a semantic locator entirely.
	for _, c := range candidates {
		for _, role := range []string{"button", "input", "checkbox", "switch"} {
			if !HasRole(n, role) {
				continue
			}
			q := c
			q.Role = role
			if len(q.Resolve(t)) == 1 {
				return q
			}
		}
	}
	if loc, ok := plainAnchored(n, t); ok {
		return loc
	}
	return Locator{Kind: KindPath, Value: n.Path, Exact: true}
}

func plainAnchored(n *Node, t *Tree) (Locator, bool) {
	role := RoleOf(n)
	if role == "" {
		return Locator{}, false
	}
	for p := n.Parent; p != nil; p = p.Parent {
		var found Locator
		ok := false
		var walk func(m *Node)
		walk = func(m *Node) {
			if ok || m == n {
				return
			}
			if kind, words := anchorWords(m); words != "" {
				loc := Locator{Kind: KindRole, Value: role, Within: &Locator{Kind: kind, Value: words}}
				if back, err := ParseLocator(loc.String()); err == nil {
					if r := back.Resolve(t); len(r) == 1 && r[0] == n {
						found, ok = loc, true
						return
					}
				}
			}
			for _, c := range m.Children {
				walk(c)
			}
		}
		walk(p)
		if ok {
			return found, true
		}
		if isList(p) {
			break
		}
	}
	return Locator{}, false
}

func plainOtherRow(p, anchor, target *Node) bool {
	var ab, tb *Node
	for _, c := range p.Children {
		if anchor.Within(c) {
			ab = c
		}
		if target.Within(c) {
			tb = c
		}
	}
	if ab == nil || tb == nil || ab == tb {
		return false
	}
	return ab.Class == tb.Class && abs(ab.Bounds.Width()-tb.Bounds.Width()) <= 2 && ab.Bounds.Width() > 0
}

func TestNamesAreThoseOfAPlainSearch(t *testing.T) {
	var files []string
	filepath.WalkDir("..", func(p string, e os.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(p, ".xml") {
			files = append(files, p)
		}
		return nil
	})
	var screens, names, roles atomic.Int64
	t.Run("screens", func(t *testing.T) {
		for _, f := range files {
			t.Run(filepath.Base(f), func(t *testing.T) {
				t.Parallel()
				raw, err := os.ReadFile(f)
				if err != nil {
					t.Fatal(err)
				}
				parse := ParseAndroid
				if strings.Contains(string(raw), "XCUIElementType") {
					parse = ParseIOS
				}
				for seed := int64(0); seed < 3; seed++ {
					tree, err := parse(raw)
					if err != nil || tree.Root == nil {
						return
					}
					shuffleWords(tree, seed)
					if seed == 2 {
						splitWindows(tree)
					}
					screens.Add(1)
					quick := newDeriver(tree)
					all := tree.All()
					r := rand.New(rand.NewSource(seed))
					for i := 0; i < 2000 && len(all) > 0; i++ {
						p, a, b := all[r.Intn(len(all))], all[r.Intn(len(all))], all[r.Intn(len(all))]
						if len(p.Children) > 0 {
							a, b = p.Children[r.Intn(len(p.Children))], p.Children[r.Intn(len(p.Children))]
							if len(a.Children) > 0 {
								a = a.Children[0]
							}
						}
						if otherRow(p, a, b) != plainOtherRow(p, a, b) {
							t.Errorf("seed %d: otherRow(%s, %s, %s) differs", seed, p.Path, a.Path, b.Path)
						}
					}
					for i, n := range tree.All() {
						if seed > 0 && i%6 != 0 {
							continue
						}
						got, want := quick.derive(n), plainDerive(n, tree)
						if got.String() != want.String() {
							t.Errorf("seed %d, %s: got %s, want %s", seed, n.Path, got, want)
						}
						names.Add(1)
						if want.Kind == KindRole {
							roles.Add(1)
						}
					}
				}
			})
		}
	})
	t.Logf("%d screens, %d names, %d by a role within a text", screens.Load(), names.Load(), roles.Load())
	if screens.Load() < 100 || roles.Load() < 100 {
		t.Error("too few to mean anything")
	}
}

// shuffleWords gives a screen's elements each other's words, a few of them
// many times over; seed 0 leaves it as it was.
func shuffleWords(tree *Tree, seed int64) {
	if seed == 0 {
		return
	}
	r := rand.New(rand.NewSource(seed))
	words := []string{"", "", "Edit", "edit", "Edit: 2", "Don\u2019t Edit", `"Edit"`, "Edit within 3 days", "Edit,nth=2", "Edit,role=button"}
	for _, n := range tree.All() {
		if r.Intn(3) == 0 {
			n.TestID = ""
		}
		switch r.Intn(4) {
		case 0:
			n.Text = words[r.Intn(len(words))]
		case 1:
			n.Label = words[r.Intn(len(words))]
		}
	}
}

// splitWindows puts a second app's window behind the screen's own, with the
// same words in it.
func splitWindows(tree *Tree) {
	var copyOf func(n, parent *Node) *Node
	copyOf = func(n, parent *Node) *Node {
		c := *n
		c.Parent, c.Children, c.Package = parent, nil, "behind"
		c.Path = "behind" + n.Path
		for _, k := range n.Children {
			c.Children = append(c.Children, copyOf(k, &c))
		}
		return &c
	}
	var behind []*Node
	for _, w := range tree.Root.Children {
		behind = append(behind, copyOf(w, tree.Root))
		w.Package = "front"
	}
	tree.Root.Children = append(behind, tree.Root.Children...)
	for _, w := range tree.Root.Children {
		w.Window = true
	}
	tree.Windowed = true
}

func TestALongPageOfRepeatedLabelsIsNamedQuickly(t *testing.T) {
	var b strings.Builder
	b.WriteString(`<hierarchy><node class="android.webkit.WebView" scrollable="true" displayed="true" bounds="[0,0][1000,2000]">`)
	for i := 0; i < 1500; i++ {
		fmt.Fprintf(&b, `<node class="android.widget.TextView" text="Line %d" displayed="true" bounds="[0,%d][500,%d]"/>`, i, i*20, i*20+20)
		fmt.Fprintf(&b, `<node class="android.view.View" text="edit" clickable="true" enabled="true" displayed="true" bounds="[500,%d][900,%d]"/>`, i*20, i*20+20)
	}
	b.WriteString(`</node></hierarchy>`)
	tree, err := ParseAndroid([]byte(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if n := len(tree.Map()); n < 1000 {
		t.Fatalf("map listed %d elements", n)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("naming 1500 links took %s", took)
	}
}
