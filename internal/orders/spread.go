package orders

import (
	"errors"
	"math/big"
)

// errSpread means the items cannot be split to the charge.
var errSpread = errors.New("orders: items cannot be spread over the charge")

// Spread returns the part of the charge that belongs to each item. The items
// add up to S and the charge to charge; the difference (shipping, tax, a
// discount) is shared in proportion to the items, rounded toward zero, and
// whatever the rounding leaves goes to the largest item (the first of equals),
// so the parts add up to the charge exactly. Items must be positive.
func Spread(items []int64, charge int64) ([]int64, error) {
	if len(items) == 0 || charge <= 0 {
		return nil, errSpread
	}
	var sum int64
	largest := 0
	for i, v := range items {
		if v <= 0 {
			return nil, errSpread
		}
		sum += v
		if v > items[largest] { //nolint:gosec // largest is always a valid index
			largest = i
		}
	}
	diff := charge - sum
	out := make([]int64, len(items))
	var shared int64
	for i, v := range items {
		share := new(big.Int).Mul(big.NewInt(diff), big.NewInt(v))
		share.Quo(share, big.NewInt(sum)) // truncates toward zero
		out[i] = v + share.Int64()
		shared += share.Int64()
	}
	out[largest] += diff - shared
	for _, v := range out {
		if v <= 0 {
			return nil, errSpread
		}
	}
	return out, nil
}
