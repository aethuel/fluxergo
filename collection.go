package fluxer

import (
	"math/rand/v2"
	"slices"
)

// Collection is a list in which everything can also be found by its ID, as in discord.js. It is a normal slice, so
// len(list) and for _, x := range list work, too.
type Collection[V any] []V

// keyed is everything a Collection can find.
type keyed interface{ key() Snowflake }

func keyOf(v any) Snowflake {
	if k, ok := v.(keyed); ok {
		return k.key()
	}
	return ""
}

// Get returns what has this ID, and nil without it.
func (c Collection[V]) Get(id Snowflake) (v V) {
	for _, x := range c {
		if keyOf(x) == id {
			return x
		}
	}
	return v
}

// Has reports whether there is something with this ID.
func (c Collection[V]) Has(id Snowflake) bool { return slices.Contains(c.Keys(), id) }

// HasAll reports whether all of these IDs occur.
func (c Collection[V]) HasAll(ids ...Snowflake) bool {
	keys := c.Keys()
	return !slices.ContainsFunc(ids, func(id Snowflake) bool { return !slices.Contains(keys, id) })
}

// HasAny reports whether one of these IDs occurs.
func (c Collection[V]) HasAny(ids ...Snowflake) bool {
	keys := c.Keys()
	return slices.ContainsFunc(ids, func(id Snowflake) bool { return slices.Contains(keys, id) })
}

// Size is the same as len.
func (c Collection[V]) Size() int { return len(c) }

// Keys returns the IDs.
func (c Collection[V]) Keys() []Snowflake {
	out := make([]Snowflake, len(c))
	for i, v := range c {
		out[i] = keyOf(v)
	}
	return out
}

// At returns what is at this place, -1 is the last one. Outside of the list it is nil.
func (c Collection[V]) At(i int) (v V) {
	if i < 0 {
		i += len(c)
	}
	if i < 0 || i >= len(c) {
		return v
	}
	return c[i]
}

// First returns the first one, nil if the list is empty.
func (c Collection[V]) First() V { return c.At(0) }

// Last returns the last one, nil if the list is empty.
func (c Collection[V]) Last() V { return c.At(-1) }

// Random returns any of them, nil if the list is empty.
func (c Collection[V]) Random() (v V) {
	if len(c) == 0 {
		return v
	}
	return c[rand.IntN(len(c))]
}

// Find returns the first one for which fn returns true, otherwise nil.
func (c Collection[V]) Find(fn func(V) bool) V { return c.At(orEnd(slices.IndexFunc(c, fn), len(c))) }

// FindLast is like Find, but starts at the end.
func (c Collection[V]) FindLast(fn func(V) bool) (v V) {
	for _, x := range slices.Backward(c) {
		if fn(x) {
			return x
		}
	}
	return v
}

func orEnd(i, end int) int {
	if i < 0 {
		return end
	}
	return i
}

// Filter returns those for which fn returns true.
func (c Collection[V]) Filter(fn func(V) bool) Collection[V] {
	out := Collection[V]{}
	for _, v := range c {
		if fn(v) {
			out = append(out, v)
		}
	}
	return out
}

// Partition returns those for which fn returns true, and the others.
func (c Collection[V]) Partition(fn func(V) bool) (yes, no Collection[V]) {
	return c.Filter(fn), c.Filter(func(v V) bool { return !fn(v) })
}

// Map turns each of them into something else: members.Map(func(m *fluxer.GuildMember) string { return m.DisplayName() }).
func (c Collection[V]) Map[U any](fn func(V) U) []U {
	out := make([]U, len(c))
	for i, v := range c {
		out[i] = fn(v)
	}
	return out
}

// FlatMap is like Map, but fn returns any number of results.
func (c Collection[V]) FlatMap[U any](fn func(V) []U) []U { return slices.Concat(c.Map(fn)...) }

// Reduce combines all of them into one value, starting with initial.
func (c Collection[V]) Reduce[U any](fn func(sum U, v V) U, initial U) U {
	for _, v := range c {
		initial = fn(initial, v)
	}
	return initial
}

// Some reports whether fn returns true for at least one.
func (c Collection[V]) Some(fn func(V) bool) bool { return slices.ContainsFunc(c, fn) }

// Every reports whether fn returns true for all of them.
func (c Collection[V]) Every(fn func(V) bool) bool {
	return !slices.ContainsFunc(c, func(v V) bool { return !fn(v) })
}

// Each calls fn for all of them.
func (c Collection[V]) Each(fn func(V)) Collection[V] {
	for _, v := range c {
		fn(v)
	}
	return c
}

// Sort returns them in another order. compare returns a negative number if a comes before b, see cmp.Compare.
func (c Collection[V]) Sort(compare func(a, b V) int) Collection[V] {
	out := slices.Clone(c)
	slices.SortStableFunc(out, compare)
	return out
}

// Reverse returns them the other way round.
func (c Collection[V]) Reverse() Collection[V] {
	out := slices.Clone(c)
	slices.Reverse(out)
	return out
}

// Concat adds others at the end. What has the same ID is only there once.
func (c Collection[V]) Concat(others ...Collection[V]) Collection[V] {
	out := slices.Clone(c)
	for _, o := range others {
		out = append(out, o.Difference(out)...)
	}
	return out
}

// Union is everything that is in one of the two lists.
func (c Collection[V]) Union(other Collection[V]) Collection[V] { return c.Concat(other) }

// Intersection is what is in both lists.
func (c Collection[V]) Intersection(other Collection[V]) Collection[V] {
	keys := other.keySet()
	return c.Filter(func(v V) bool { return keys[keyOf(v)] })
}

// Difference is what is not in the other list.
func (c Collection[V]) Difference(other Collection[V]) Collection[V] {
	keys := other.keySet()
	return c.Filter(func(v V) bool { return !keys[keyOf(v)] })
}

// SymmetricDifference is what is only in one of the two lists.
func (c Collection[V]) SymmetricDifference(other Collection[V]) Collection[V] {
	return append(c.Difference(other), other.Difference(c)...)
}

func (c Collection[V]) keySet() map[Snowflake]bool {
	out := make(map[Snowflake]bool, len(c))
	for _, v := range c {
		out[keyOf(v)] = true
	}
	return out
}
