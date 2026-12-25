package eval

import "time"

// Counters filled in only by builds with the dkstats tag.
type dictCounters struct {
	keys, lookups, sets, visits, memoHits int
	keyTime, lookupTime, setTime          time.Duration
	maxKey                                string // longest Key, as decimal
	maxKeyLen                             float64
	maxRetained                           int
	inHAMT                                int // checked by Force
}

var dictStats dictCounters

func (c *dictCounters) lookupDone(start time.Time) {
	c.inHAMT--
	c.lookups++
	c.lookupTime += time.Since(start)
}

func (c *dictCounters) setDone(start time.Time) {
	c.inHAMT--
	c.sets++
	c.setTime += time.Since(start)
}

func (c *dictCounters) enter() time.Time {
	c.inHAMT++
	return time.Now()
}

func (c *dictCounters) leave(time.Time) { c.inHAMT-- }
