package uitree

// deriver names the elements of one screen. It keeps what each search of the
// screen found: a page whose links share a label asked the same ones again for
// every link, and map took minutes on a long article (CHALLENGES 560).
type deriver struct {
	t     *Tree
	found map[search][]*Node
	reads map[search][]*Node
}

// search is a locator without a scope, or for reads the scope of a role.
type search struct {
	kind        Kind
	value, role string
	exact       bool
}

func newDeriver(t *Tree) *deriver {
	return &deriver{t: t, found: map[search][]*Node{}, reads: map[search][]*Node{}}
}

func (d *deriver) resolve(l Locator) []*Node {
	k := search{l.Kind, l.Value, l.Role, l.Exact}
	r, ok := d.found[k]
	if !ok {
		r = l.Resolve(d.t)
		d.found[k] = r
	}
	return r
}

// reread is what loc, a role within some words, finds once printed and read
// back, as a caller sends it.
func (d *deriver) reread(loc Locator) []*Node {
	k := search{kind: loc.Within.Kind, value: loc.Within.Value, role: loc.Value}
	r, ok := d.reads[k]
	if !ok {
		if back, err := ParseLocator(loc.String()); err == nil {
			r = back.Resolve(d.t)
		}
		d.reads[k] = r
	}
	return r
}
