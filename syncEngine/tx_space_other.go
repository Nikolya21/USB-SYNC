//go:build !windows && !linux

package syncEngine

import "math"

// Other platforms rely on successful staging of the whole copy.
func availableBytes(string) (uint64, error) { return math.MaxUint64, nil }
