package eval

// Experimental switches for how evaluator-built dictionary keys are
// represented. The defaults keep the string form; only the dkexp build tag
// changes them from outside the package.

const (
	dictKeyString = iota // one string per key
	dictKeyFlat          // the same string, built in one traversal
	dictKeyNodes         // long keys are trees of nodes, shared within one key
	dictKeyCached        // as dictKeyNodes, with nodes memoized on the values
)

var (
	dictKeyMode = dictKeyString
	// dictKeyShortLimit is the longest Key that node modes keep as a string.
	dictKeyShortLimit = 256
	// dictHashMode selects an artificial hash: "", "const", "low", "deep" or "alt".
	dictHashMode string
	// dictNoSig skips the walk over a dict that only fills in a method's displayed type.
	dictNoSig bool
)

// Deliberately broken variants, used to check that the tests can fail.
var (
	dictKeyShareCyclic       bool // share nodes that contain "(...)" or "{...}"
	dictKeyShareGeneric      bool // share nodes that contain a generic struct
	dictKeyShareInitializing bool // share nodes that contain a struct in init
	dictKeyCompareByValue    bool // compare node keys with the Les == operator
)

// dictKey is the key the HAMT works with. When node is nil it is the DictKey
// itself; otherwise DictKey.Key is empty and node stands for it.
type dictKey struct {
	DictKey
	node *keyNode
}

// makeKey is makeDictKey for keys that stay inside the evaluator.
func makeKey(v Value) (dictKey, error) {
	if dictStatsOn {
		return makeKeyCounted(v)
	}
	return makeKeyInMode(v)
}

func makeKeyInMode(v Value) (dictKey, error) {
	switch dictKeyMode {
	case dictKeyFlat:
		dk, err := makeDictKeyFlat(v)
		return dictKey{DictKey: dk}, err
	case dictKeyNodes, dictKeyCached:
		return makeDictKeyNodes(v)
	}
	dk, err := makeDictKey(v)
	return dictKey{DictKey: dk}, err
}
