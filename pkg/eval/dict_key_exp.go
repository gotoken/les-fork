//go:build dkexp

package eval

import (
	"os"
	"strconv"
)

// Experiment builds read the switches from the environment.
func init() {
	switch s := os.Getenv("LES_DICT_KEY"); s {
	case "", "string":
	case "flat":
		dictKeyMode = dictKeyFlat
	case "node":
		dictKeyMode = dictKeyNodes
	case "cached":
		dictKeyMode = dictKeyCached
	default:
		panic("unknown LES_DICT_KEY: " + s)
	}
	switch s := os.Getenv("LES_DICT_HASH"); s {
	case "", "const", "low", "deep", "alt":
		dictHashMode = s
	default:
		panic("unknown LES_DICT_HASH: " + s)
	}
	dictNoSig = os.Getenv("LES_DICT_NOSIG") == "1"
	if n, err := strconv.Atoi(os.Getenv("LES_DICT_L")); err == nil {
		dictKeyShortLimit = n
	}
}
