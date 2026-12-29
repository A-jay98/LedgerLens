package receipt

import "slices"

// reconcile picks the best of several readings of one receipt. If none adds up,
// it looks for lines the readings disagree on where taking another reading makes
// the sums work, which is evidence and not a guess. Lines still in doubt are
// marked for a person.
func reconcile(rs []Receipt) Receipt {
	best := 0
	r := rs[0]
	for i, x := range rs {
		if better(x, r) {
			best, r = i, x
		}
	}
	r.Items = append([]Item(nil), r.Items...)
	if r.Balanced() {
		// The sums prove the prices, whatever the quantity line said.
		for i := range r.Items {
			r.Items[i].Unsure = false
		}
		return r
	}
	// The summary lines, if another reading agrees with itself about them.
	if !r.summed() {
		for _, o := range rs {
			if o.summed() {
				r.Subtotal, r.Tax, r.Total, r.HasSubtotal, r.HasTotal = o.Subtotal, o.Tax, o.Total, true, true
				break
			}
		}
	}
	// A correction: another reading of a line, or (at -1) a line this reading missed.
	type swap struct {
		at   int
		item Item
	}
	var swaps []swap
	for k, o := range rs {
		if k == best {
			continue
		}
		pairs := align(r.Items, o.Items)
		seen := make([]bool, len(o.Items))
		for _, p := range pairs {
			seen[p[1]] = true
		}
		for j, it := range o.Items {
			if !seen[j] && it.Bottom > 0 {
				swaps = append(swaps, swap{-1, it})
			}
		}
		for _, p := range pairs {
			a, b := r.Items[p[0]], o.Items[p[1]]
			if a.Net() != b.Net() {
				swaps = append(swaps, swap{p[0], b})
			}
		}
	}
	use := func(s swap) {
		if s.at < 0 {
			k := 0
			for k < len(r.Items) && r.Items[k].Top < s.item.Top {
				k++
			}
			r.Items = slices.Insert(r.Items, k, s.item)
			return
		}
		it := &r.Items[s.at]
		it.Price, it.Discount, it.Quantity, it.Unsure = s.item.Price, s.item.Discount, s.item.Quantity, false
	}
	off := r.Off()
	gain := func(s swap) int64 {
		if s.at < 0 {
			return s.item.Net()
		}
		return s.item.Net() - r.Items[s.at].Net()
	}
	for i, s := range swaps {
		if off != 0 && gain(s) == off {
			use(s)
			break
		}
		for _, t := range swaps[:i] {
			if off != 0 && (t.at != s.at) && gain(s)+gain(t) == off {
				// The insertion last: it moves the places after it.
				if s.at < 0 {
					s, t = t, s
				}
				use(s)
				use(t)
				off = 0
				break
			}
		}
		if off == 0 {
			break
		}
	}
	if r.Balanced() {
		for i := range r.Items {
			r.Items[i].Unsure = false
		}
		return r
	}
	for _, s := range swaps {
		if s.at >= 0 {
			r.Items[s.at].Unsure = true
		}
	}
	for i := range r.Items {
		if r.HasTotal && r.Items[i].Net() > r.Total {
			r.Items[i].Unsure = true
		}
	}
	return r
}

// summed reports whether subtotal, tax and total were read and agree.
func (r Receipt) summed() bool {
	return r.HasSubtotal && r.HasTotal && r.Total > 0 && r.Subtotal+r.Tax == r.Total
}

func better(a, b Receipt) bool {
	rank := func(r Receipt) (int, int64) {
		s := 0
		if r.Balanced() {
			s += 4
		}
		if r.summed() {
			s += 2
		}
		if len(r.Items) > 0 {
			s++
		}
		return s, abs(r.Off())
	}
	ra, oa := rank(a)
	rb, ob := rank(b)
	if ra != rb {
		return ra > rb
	}
	return oa < ob
}

// align pairs the items of two readings that are the same line: by item number,
// else by name and place on the page.
func align(a, b []Item) [][2]int {
	var out [][2]int
	used := make([]bool, len(b))
	for i, x := range a {
		for j, y := range b {
			if used[j] {
				continue
			}
			sameCode := x.Code != "" && x.Code == y.Code
			samePlace := x.Bottom > 0 && y.Bottom > 0 && abs(int64(((x.Top+x.Bottom)-(y.Top+y.Bottom))*5000)) < int64((x.Bottom-x.Top)*4000)
			if samePlace || sameCode && x.Bottom == 0 {
				used[j] = true
				out = append(out, [2]int{i, j})
				break
			}
		}
	}
	return out
}
