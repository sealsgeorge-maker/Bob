package phrasestream

// node represents a node in a radix trie. Edges are stored in a
// fixed-size array indexed by byte value for O(1) child lookup.
type node struct {
	prefix []byte
	leaf   *leaf
	edges  [256]*node
}

// leaf stores the full insertion key and its associated callback.
type leaf struct {
	key []byte
	val callback
}

func (n *node) isLeaf() bool {
	return n.leaf != nil
}

func (n *node) getEdge(label byte) *node {
	return n.edges[label]
}

// tree is a radix trie mapping byte-string keys to callbacks.
type tree struct {
	root *node
}

func newTree() *tree {
	return &tree{root: &node{}}
}

// longestPrefix returns the length of the shared prefix of a and b.
func longestPrefix(a, b []byte) int {
	n := min(len(a), len(b))
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			return i
		}
	}
	return n
}

// Insert adds or updates a key in the trie.
func (t *tree) Insert(key []byte, val callback) {
	n := t.root
	search := key

	for {
		if len(search) == 0 {
			n.leaf = &leaf{key: key, val: val}
			return
		}

		child := n.edges[search[0]]

		if child == nil {
			n.edges[search[0]] = &node{
				prefix: search,
				leaf:   &leaf{key: key, val: val},
			}
			return
		}

		common := longestPrefix(search, child.prefix)

		// Full prefix match: consume and continue down the trie.
		if common == len(child.prefix) {
			search = search[common:]
			n = child
			continue
		}

		// Partial match: split the existing node.
		split := &node{
			prefix: search[:common],
		}
		n.edges[search[0]] = split

		// Re-attach the existing child under the split node.
		split.edges[child.prefix[common]] = child
		child.prefix = child.prefix[common:]

		// Remaining search bytes after the common prefix.
		search = search[common:]
		if len(search) == 0 {
			split.leaf = &leaf{key: key, val: val}
			return
		}

		split.edges[search[0]] = &node{
			prefix: search,
			leaf:   &leaf{key: key, val: val},
		}
		return
	}
}
