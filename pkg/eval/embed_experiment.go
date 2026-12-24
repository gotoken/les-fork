package eval

import (
	"os"
	"slices"
	"strings"
)

// EmbedMode selects how a generic embedded instance is re-specialized.
// Experiment only; not for submission.
//
//	""        baseline: overwrite TypeArgs in place
//	"a"       clone a non-fresh instance when TypeArgs differ; drop typeArgsRep
//	"akeep"   like "a" but keep the original typeArgsRep on the clone
//	"b"       keep the concrete TypeArgs of a non-fresh instance; fill only missing
//	          or Unknown ones from the outer struct, on a clone
//	"bstrict" never touch a non-fresh instance
var EmbedMode = os.Getenv("LES_EMBED_MODE")

func respecializeEmbedded(inst *StructInstance, lookupName, embName string, sub *StructInstance, args []string, fresh map[*StructInstance]bool) {
	if EmbedMode == "" || fresh[sub] {
		sub.TypeArgs = args
		return
	}
	if EmbedMode == "bstrict" {
		return
	}
	if EmbedMode == "b" && len(sub.TypeArgs) == len(args) {
		merged := slices.Clone(sub.TypeArgs)
		for i, a := range merged {
			if a == "Unknown" {
				merged[i] = args[i]
			}
		}
		args = merged
	}
	if slices.Equal(sub.TypeArgs, args) {
		return
	}
	clone := *sub // Fields and Embedded maps are shared, so thunks are shared
	clone.TypeArgs = args
	clone.IsInitializing = false
	if EmbedMode != "akeep" {
		clone.typeArgsRep = nil
	}
	fName := lookupName
	if i := strings.LastIndex(fName, "::"); i >= 0 {
		fName = fName[i+2:]
	}
	inst.Embedded[lookupName] = &clone
	for _, k := range []string{lookupName, embName, fName} {
		if v, ok := inst.Fields[k]; ok {
			if ev, done := PeekEvaluated(v); done && ev == Value(sub) {
				inst.Fields[k] = &clone
			}
		}
	}
}
