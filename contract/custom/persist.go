package custom

type tree[V any] struct {
	key         string
	value       V
	height      int
	left, right *tree[V]
}

func (t *tree[V]) get(key string) (V, bool) {
	switch {
	case t == nil:
		var none V
		return none, false
	case key < t.key:
		return t.left.get(key)
	case key > t.key:
		return t.right.get(key)
	}
	return t.value, true
}

func (t *tree[V]) put(key string, value V) *tree[V] {
	switch {
	case t == nil:
		return &tree[V]{key: key, value: value, height: 1}
	case key < t.key:
		return balanced(t.key, t.value, t.left.put(key, value), t.right)
	case key > t.key:
		return balanced(t.key, t.value, t.left, t.right.put(key, value))
	}
	return node(key, value, t.left, t.right)
}

func (t *tree[V]) tall() int {
	if t == nil {
		return 0
	}
	return t.height
}

func node[V any](key string, value V, left, right *tree[V]) *tree[V] {
	return &tree[V]{key: key, value: value, height: max(left.tall(), right.tall()) + 1, left: left, right: right}
}

func balanced[V any](key string, value V, l, r *tree[V]) *tree[V] {
	switch {
	case l.tall() > r.tall()+1 && l.left.tall() >= l.right.tall():
		return node(l.key, l.value, l.left, node(key, value, l.right, r))
	case l.tall() > r.tall()+1:
		return node(l.right.key, l.right.value, node(l.key, l.value, l.left, l.right.left), node(key, value, l.right.right, r))
	case r.tall() > l.tall()+1 && r.right.tall() >= r.left.tall():
		return node(r.key, r.value, node(key, value, l, r.left), r.right)
	case r.tall() > l.tall()+1:
		return node(r.left.key, r.left.value, node(key, value, l, r.left.left), node(r.key, r.value, r.left.right, r.right))
	}
	return node(key, value, l, r)
}
