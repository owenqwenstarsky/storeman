package hunt

import (
	"path/filepath"

	"github.com/owenqwenstarsky/storeman/internal/fsys"
)

// vcsDirs are never descended into during discovery.
var vcsDirs = map[string]bool{".git": true, ".hg": true, ".svn": true, ".jj": true}

// Detector matches directories against rules.
type Detector struct {
	byName      map[string][]*Rule // rules with Names and no InsideMarkers
	insideRules []*Rule            // rules requiring InsideMarkers
	allNames    map[string]bool    // every rule name (for activity exclusion)
	markers     map[string]bool    // every inside marker
}

// NewDetector indexes rules for fast matching.
func NewDetector(rules []Rule) *Detector {
	d := &Detector{byName: map[string][]*Rule{}, allNames: map[string]bool{}, markers: map[string]bool{}}
	for i := range rules {
		r := &rules[i]
		for _, n := range r.Names {
			d.allNames[n] = true
		}
		if len(r.InsideMarkers) > 0 {
			d.insideRules = append(d.insideRules, r)
			for _, m := range r.InsideMarkers {
				d.markers[m] = true
			}
			continue
		}
		for _, n := range r.Names {
			d.byName[n] = append(d.byName[n], r)
		}
	}
	return d
}

type nameSet map[string]bool

func names(entries []fsys.DirEntry) nameSet {
	s := make(nameSet, len(entries))
	for _, e := range entries {
		s[e.Name] = true
	}
	return s
}

func (s nameSet) anyMatch(patterns []string) bool {
	for _, p := range patterns {
		if s[p] {
			return true
		}
		if hasMeta(p) {
			for n := range s {
				if ok, _ := filepath.Match(p, n); ok {
					return true
				}
			}
		}
	}
	return false
}

// hasAll reports whether s matches at least one pattern of every group.
func (s nameSet) hasAll(groups [][]string) bool {
	for _, g := range groups {
		if !s.anyMatch(g) {
			return false
		}
	}
	return true
}

func hasMeta(p string) bool {
	for _, c := range p {
		if c == '*' || c == '?' || c == '[' {
			return true
		}
	}
	return false
}

// MatchChild returns the rule matching child directory name given its
// parent's entries, or nil.
func (d *Detector) MatchChild(child string, parent nameSet) *Rule {
	for _, r := range d.byName[child] {
		if len(r.ParentMarkers) == 0 || parent.anyMatch(r.ParentMarkers) {
			return r
		}
	}
	return nil
}

// MatchSelf returns a rule matched by the directory's own contents
// (InsideMarkers), or nil. parent lazily lists the parent directory and is
// only called for rules that also require ParentMarkers.
func (d *Detector) MatchSelf(name string, own nameSet, parent func() nameSet) *Rule {
	for _, r := range d.insideRules {
		if len(r.Names) > 0 {
			ok := false
			for _, n := range r.Names {
				if n == name {
					ok = true
				}
			}
			if !ok {
				continue
			}
		}
		if !own.anyMatch(r.InsideMarkers) || !own.hasAll(r.Requires) {
			continue
		}
		if len(r.ParentMarkers) > 0 && (parent == nil || !parent().anyMatch(r.ParentMarkers)) {
			continue
		}
		return r
	}
	return nil
}

// hasInsideMarker reports whether entries contain any inside marker, used
// to skip artifact directories when measuring project activity.
func (d *Detector) hasInsideMarker(own nameSet) bool {
	for m := range d.markers {
		if own[m] {
			return true
		}
	}
	return false
}
