package fluxer

import "iter"

// Cache is what the client keeps in memory of one kind, for example guild.Roles.Cache. It answers at once and without a
// request, and can do the same as a Collection. What it returns is a snapshot that others use as well, so do not modify it.
type Cache[V any] struct{ src cacheSource[V] }

type cacheSource[V any] interface {
	get(id Snowflake) V
	values() []V
	size() int
}

// Get returns what has this ID, and nil if the client does not know it.
func (c Cache[V]) Get(id Snowflake) (v V) {
	if c.src != nil {
		v = c.src.get(id)
	}
	return v
}

// Has reports whether the client knows this ID.
func (c Cache[V]) Has(id Snowflake) bool { return any(c.Get(id)) != any(*new(V)) }

// Size is how many there are.
func (c Cache[V]) Size() int {
	if c.src == nil {
		return 0
	}
	return c.src.size()
}

// Values returns all of them: for _, role := range guild.Roles.Cache.Values().
func (c Cache[V]) Values() Collection[V] {
	if c.src == nil {
		return nil
	}
	return c.src.values()
}

// All goes through all of them with their IDs: for id, role := range guild.Roles.Cache.All().
func (c Cache[V]) All() iter.Seq2[Snowflake, V] {
	return func(yield func(Snowflake, V) bool) {
		for _, v := range c.Values() {
			if !yield(keyOf(v), v) {
				return
			}
		}
	}
}

// HasAll reports whether the client knows all of these IDs.
func (c Cache[V]) HasAll(ids ...Snowflake) bool {
	for _, id := range ids {
		if !c.Has(id) {
			return false
		}
	}
	return true
}

// HasAny reports whether the client knows one of these IDs.
func (c Cache[V]) HasAny(ids ...Snowflake) bool {
	for _, id := range ids {
		if c.Has(id) {
			return true
		}
	}
	return false
}

// Keys returns the IDs.
func (c Cache[V]) Keys() []Snowflake { return c.Values().Keys() }

// At returns what is at this place, see Collection.At.
func (c Cache[V]) At(i int) V { return c.Values().At(i) }

// First returns the first one, nil if there is none.
func (c Cache[V]) First() V { return c.Values().First() }

// Last returns the last one, nil if there is none.
func (c Cache[V]) Last() V { return c.Values().Last() }

// Random returns any of them, nil if there is none.
func (c Cache[V]) Random() V { return c.Values().Random() }

// Find returns the first one for which fn returns true, otherwise nil.
func (c Cache[V]) Find(fn func(V) bool) V { return c.Values().Find(fn) }

// FindLast is like Find, but starts at the end.
func (c Cache[V]) FindLast(fn func(V) bool) V { return c.Values().FindLast(fn) }

// Filter returns those for which fn returns true.
func (c Cache[V]) Filter(fn func(V) bool) Collection[V] { return c.Values().Filter(fn) }

// Partition returns those for which fn returns true, and the others.
func (c Cache[V]) Partition(fn func(V) bool) (yes, no Collection[V]) { return c.Values().Partition(fn) }

// Map turns each of them into something else, see Collection.Map.
func (c Cache[V]) Map[U any](fn func(V) U) []U { return c.Values().Map(fn) }

// FlatMap is like Map, but fn returns any number of results.
func (c Cache[V]) FlatMap[U any](fn func(V) []U) []U { return c.Values().FlatMap(fn) }

// Reduce combines all of them into one value, starting with initial.
func (c Cache[V]) Reduce[U any](fn func(sum U, v V) U, initial U) U {
	return c.Values().Reduce(fn, initial)
}

// Some reports whether fn returns true for at least one.
func (c Cache[V]) Some(fn func(V) bool) bool { return c.Values().Some(fn) }

// Every reports whether fn returns true for all of them.
func (c Cache[V]) Every(fn func(V) bool) bool { return c.Values().Every(fn) }

// Each calls fn for all of them.
func (c Cache[V]) Each(fn func(V)) Collection[V] { return c.Values().Each(fn) }

// Sort returns them in another order, see Collection.Sort.
func (c Cache[V]) Sort(compare func(a, b V) int) Collection[V] { return c.Values().Sort(compare) }

// Concat returns them together with others.
func (c Cache[V]) Concat(others ...Collection[V]) Collection[V] { return c.Values().Concat(others...) }

// Intersection is what is also in the other list.
func (c Cache[V]) Intersection(other Collection[V]) Collection[V] {
	return c.Values().Intersection(other)
}

// Difference is what is not in the other list.
func (c Cache[V]) Difference(other Collection[V]) Collection[V] { return c.Values().Difference(other) }
