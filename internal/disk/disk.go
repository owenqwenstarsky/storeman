// Package disk reports volume capacity and free space.
package disk

// Stats describes the volume containing a path.
type Stats struct {
	// ID identifies the volume so deltas can be grouped per volume.
	ID    string
	Total int64
	Free  int64 // bytes available to the current user
}

// Used returns Total-Free.
func (s Stats) Used() int64 { return s.Total - s.Free }
