//go:build !dkstats

package eval

const dictStatsOn = false

func makeKeyCounted(v Value) (dictKey, error) { return makeKeyInMode(v) }

// ReportDictStats does nothing without the dkstats tag.
func ReportDictStats(keep ...any) {}
