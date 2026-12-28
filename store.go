package fluxer

// store is a map that remembers the order, like the one in JavaScript. Whoever uses it needs the lock of the cache.
type store[V keyed] struct {
	list  []V               // deleted ones leave a hole until the next cleanup
	index map[Snowflake]int // only once searching the list would take too long
	holes int
	none  V
}

const indexFrom = 48

func (s *store[V]) len() int {
	if s == nil {
		return 0
	}
	return len(s.list) - s.holes
}

func (s *store[V]) isHole(v V) bool { return any(v) == any(s.none) }

func (s *store[V]) find(id Snowflake) int {
	if s == nil {
		return -1
	}
	if s.index != nil {
		if i, ok := s.index[id]; ok {
			return i
		}
		return -1
	}
	for i, v := range s.list {
		if !s.isHole(v) && v.key() == id {
			return i
		}
	}
	return -1
}

func (s *store[V]) get(id Snowflake) (v V) {
	if i := s.find(id); i >= 0 {
		v = s.list[i]
	}
	return v
}

// put replaces what has the same ID or adds it at the end, and returns what was there before.
func (s *store[V]) put(v V) (old V) {
	id := v.key()
	if i := s.find(id); i >= 0 {
		old, s.list[i] = s.list[i], v
		return old
	}
	s.list = append(s.list, v)
	if s.index != nil {
		s.index[id] = len(s.list) - 1
	} else if len(s.list) > indexFrom {
		s.rebuild()
	}
	return old
}

func (s *store[V]) remove(id Snowflake) (old V) {
	i := s.find(id) // -1 also for a missing store
	if i < 0 {
		return old
	}
	old, s.list[i] = s.list[i], s.none
	s.holes++
	if s.index != nil {
		delete(s.index, id)
	}
	if s.holes > 16 && s.holes > len(s.list)/2 || s.holes == len(s.list) {
		s.rebuild()
	}
	return old
}

// rebuild closes the holes.
func (s *store[V]) rebuild() {
	list := s.values()
	s.list, s.holes, s.index = list, 0, nil
	if len(list) > indexFrom {
		s.index = make(map[Snowflake]int, len(list))
		for i, v := range list {
			s.index[v.key()] = i
		}
	}
}

// values returns a copy, the oldest first.
func (s *store[V]) values() []V {
	if s.len() == 0 {
		return nil
	}
	out := make([]V, 0, s.len())
	for _, v := range s.list {
		if !s.isHole(v) {
			out = append(out, v)
		}
	}
	return out
}

// trim removes the oldest ones until at most limit are left. What keep wants to have stays anyway.
func (s *store[V]) trim(limit int, keep func(V) bool) {
	if limit < 0 {
		return
	}
	for i := 0; s.len() > limit && i < len(s.list); i++ {
		if v := s.list[i]; !s.isHole(v) && (keep == nil || !keep(v)) {
			s.remove(v.key())
			if s.holes == 0 { // it was rebuilt
				i = -1
			}
		}
	}
}

// sweep removes everything for which fn returns true.
func (s *store[V]) sweep(fn func(V) bool) (n int) {
	if s == nil {
		return 0
	}
	for i, v := range s.list {
		if !s.isHole(v) && fn(v) {
			s.list[i] = s.none
			s.holes++
			n++
		}
	}
	if n > 0 {
		s.rebuild()
	}
	return n
}
