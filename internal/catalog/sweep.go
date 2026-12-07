package catalog

import (
	"context"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/owenqwenstarsky/storeman/internal/clean"
	"github.com/owenqwenstarsky/storeman/internal/fsys"
	"github.com/owenqwenstarsky/storeman/internal/safety"
	"github.com/owenqwenstarsky/storeman/internal/scan"
)

// Method is how an entry would be cleaned.
type Method int

const (
	// MethodDelete removes the path (trash or permanent).
	MethodDelete Method = iota
	// MethodCommand runs the tool's own cleanup command.
	MethodCommand
	// MethodInfo cannot be cleaned by Storeman; see the hint.
	MethodInfo
)

func (m Method) String() string {
	return [...]string{"delete", "command", "info"}[m]
}

// Entry is one resolved, measurable item of a location.
type Entry struct {
	ID     string
	Path   string // empty for command-only entries
	Label  string
	Info   fsys.FileInfo
	Usage  scan.Usage
	Sized  bool
	Method Method
	Native *clean.Command
	// Estimate overrides Usage for display when HasEstimate.
	Estimate    int64
	HasEstimate bool
	Note        string
}

// Bytes returns the entry's size for display/selection totals.
func (e Entry) Bytes(apparent bool) int64 {
	if e.HasEstimate {
		return e.Estimate
	}
	return e.Usage.Bytes(apparent)
}

// Group is a location with its resolved entries.
type Group struct {
	Loc     *Location
	Entries []Entry
}

// Bytes sums entry sizes.
func (g Group) Bytes(apparent bool) int64 {
	var n int64
	for _, e := range g.Entries {
		n += e.Bytes(apparent)
	}
	return n
}

// Sized reports whether all entries have been measured.
func (g Group) Sized() bool {
	for _, e := range g.Entries {
		if !e.Sized {
			return false
		}
	}
	return true
}

// Method returns the group's cleaning method (that of its first entry).
func (g Group) Method() Method {
	if len(g.Entries) == 0 {
		return MethodInfo
	}
	return g.Entries[0].Method
}

// Sweeper resolves and sizes catalog locations, exposing live snapshots.
type Sweeper struct {
	env      Env
	locs     []Location
	threads  int
	Progress *scan.Progress

	mu      sync.Mutex
	groups  []*Group
	removed map[string]bool

	resolved atomic.Bool
	done     atomic.Bool
	elapsed  atomic.Int64
}

// NewSweeper creates a sweeper over locs.
func NewSweeper(env Env, locs []Location, threads int) *Sweeper {
	return &Sweeper{env: env, locs: locs, threads: scan.Threads(threads), Progress: &scan.Progress{}, removed: map[string]bool{}}
}

// Done reports whether Run finished.
func (s *Sweeper) Done() bool { return s.done.Load() }

// Resolved reports whether paths have been resolved (sizes may be pending).
func (s *Sweeper) Resolved() bool { return s.resolved.Load() }

// Elapsed returns how long the finished run took.
func (s *Sweeper) Elapsed() time.Duration { return time.Duration(s.elapsed.Load()) }

// Run resolves all locations, then sizes every entry concurrently.
func (s *Sweeper) Run(ctx context.Context) {
	start := time.Now()
	defer func() {
		s.elapsed.Store(int64(time.Since(start)))
		s.done.Store(true)
	}()

	var applicable []*Location
	for i := range s.locs {
		if s.locs[i].AppliesTo(s.env.GOOS) {
			applicable = append(applicable, &s.locs[i])
		}
	}
	groups := make([]*Group, len(applicable))
	var wg sync.WaitGroup
	for i, loc := range applicable {
		wg.Add(1)
		go func(i int, loc *Location) {
			defer wg.Done()
			groups[i] = &Group{Loc: loc, Entries: s.resolve(ctx, loc)}
		}(i, loc)
	}
	wg.Wait()
	removeGenericOverlaps(groups)

	var kept []*Group
	for _, g := range groups {
		if len(g.Entries) > 0 {
			kept = append(kept, g)
		}
	}
	order := map[Category]int{}
	for i, c := range CategoryOrder {
		order[c] = i
	}
	sort.SliceStable(kept, func(i, j int) bool { return order[kept[i].Loc.Category] < order[kept[j].Loc.Category] })
	s.mu.Lock()
	s.groups = kept
	s.mu.Unlock()
	s.resolved.Store(true)

	s.sizeAll(ctx, kept, nil)
}

type job struct {
	g *Group
	i int
}

// sizeAll measures entries; only is an optional set of entry IDs.
func (s *Sweeper) sizeAll(ctx context.Context, groups []*Group, only map[string]bool) {
	var jobs []job
	for _, g := range groups {
		s.mu.Lock()
		for i := range g.Entries {
			if only == nil || only[g.Entries[i].ID] {
				jobs = append(jobs, job{g, i})
			}
		}
		s.mu.Unlock()
	}
	parallel := 6
	per := max(2, s.threads/parallel)
	sem := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	for _, j := range jobs {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(j job) {
			defer wg.Done()
			defer func() { <-sem }()
			s.sizeOne(ctx, j, per)
		}(j)
	}
	wg.Wait()
}

func (s *Sweeper) sizeOne(ctx context.Context, j job, threads int) {
	s.mu.Lock()
	e := j.g.Entries[j.i]
	s.mu.Unlock()
	loc := j.g.Loc
	var (
		u      scan.Usage
		info   fsys.FileInfo
		est    int64
		hasEst bool
	)
	if loc.Estimate != nil {
		if n, err := loc.Estimate(ctx, s.env); err == nil {
			est, hasEst = n, true
		}
	}
	if e.Path != "" {
		info, _ = fsys.Identity(s.env.FS, e.Path)
		u = scan.Size(ctx, s.env.FS, e.Path, scan.Options{Threads: threads, OneFileSystem: true, Progress: s.Progress})
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := &j.g.Entries[j.i]
	cur.Usage = u
	cur.Info = info
	cur.Estimate, cur.HasEstimate = est, hasEst
	cur.Sized = ctx.Err() == nil
}

// Resize re-measures entries by ID (e.g. after running a cleanup command).
func (s *Sweeper) Resize(ctx context.Context, ids []string) {
	only := map[string]bool{}
	for _, id := range ids {
		only[id] = true
	}
	s.mu.Lock()
	groups := append([]*Group(nil), s.groups...)
	for _, g := range groups {
		for i := range g.Entries {
			if only[g.Entries[i].ID] {
				g.Entries[i].Sized = false
			}
		}
	}
	s.mu.Unlock()
	s.sizeAll(ctx, groups, only)
}

// MarkRemoved hides entries by ID.
func (s *Sweeper) MarkRemoved(ids ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range ids {
		s.removed[id] = true
	}
}

// Snapshot returns copies of the current groups (removed entries omitted,
// empty groups dropped).
func (s *Sweeper) Snapshot() []Group {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Group, 0, len(s.groups))
	for _, g := range s.groups {
		cp := Group{Loc: g.Loc}
		for _, e := range g.Entries {
			if !s.removed[e.ID] {
				cp.Entries = append(cp.Entries, e)
			}
		}
		if len(cp.Entries) > 0 {
			out = append(out, cp)
		}
	}
	return out
}

// resolve expands a location into entries (unsized).
func (s *Sweeper) resolve(ctx context.Context, loc *Location) []Entry {
	env := s.env
	if loc.RequireTool != "" && !env.has(loc.RequireTool) {
		return nil
	}
	method, native, note := s.method(loc, loc.Native)
	if loc.NoPath {
		return []Entry{{ID: loc.ID, Label: loc.Name, Method: method, Native: native, Note: note}}
	}

	paths := s.paths(ctx, loc)
	var out []Entry
	for _, p := range paths {
		if !loc.Children {
			out = append(out, Entry{ID: loc.ID + ":" + p, Path: p, Label: p, Method: method, Native: native, Note: note})
			continue
		}
		entries, err := env.FS.ReadDir(p)
		if err != nil {
			continue
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
		for _, d := range entries {
			if skipChild[d.Name] || !globMatch(loc.ChildGlob, d.Name) {
				continue
			}
			// A name passed to a command must never be read as an option.
			if loc.ChildNative != nil && strings.HasPrefix(d.Name, "-") {
				continue
			}
			cp := filepath.Join(p, d.Name)
			if loc.MinAge > 0 {
				fi, err := env.FS.Lstat(cp)
				if err != nil || env.now().Sub(fi.ModTime) < loc.MinAge {
					continue
				}
			}
			m, n, nt := method, native, note
			if loc.ChildNative != nil {
				c := *loc.ChildNative
				c.Args = make([]string, len(loc.ChildNative.Args))
				for i, a := range loc.ChildNative.Args {
					c.Args[i] = strings.ReplaceAll(a, "{name}", d.Name)
				}
				m, n, nt = s.method(loc, &c)
			}
			out = append(out, Entry{ID: loc.ID + ":" + cp, Path: cp, Label: d.Name, Method: m, Native: n, Note: nt})
		}
	}
	return out
}

// skipChild are OS bookkeeping files never offered individually.
var skipChild = map[string]bool{".DS_Store": true, ".localized": true, "desktop.ini": true, "Thumbs.db": true}

func globMatch(globs []string, name string) bool {
	if len(globs) == 0 {
		return true
	}
	lower := strings.ToLower(name)
	for _, g := range globs {
		if ok, _ := filepath.Match(strings.ToLower(g), lower); ok {
			return true
		}
	}
	return false
}

func (s *Sweeper) method(loc *Location, native *clean.Command) (Method, *clean.Command, string) {
	if loc.Admin || loc.Risk == safety.Info {
		return MethodInfo, nil, loc.Hint
	}
	if native != nil {
		if s.env.has(native.Name) {
			return MethodCommand, native, ""
		}
		if loc.NoFallback {
			return MethodInfo, nil, native.Name + " is not installed"
		}
		return MethodDelete, nil, native.Name + " not found; files will be deleted directly"
	}
	return MethodDelete, nil, ""
}

// paths resolves the existing paths for a location.
func (s *Sweeper) paths(ctx context.Context, loc *Location) []string {
	env := s.env
	if len(loc.Lookup) > 0 && env.Run != nil && env.has(loc.Lookup[0]) {
		lctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		out, err := env.Run(lctx, loc.Lookup[0], loc.Lookup[1:])
		cancel()
		if err == nil {
			line := strings.TrimSpace(strings.SplitN(strings.TrimSpace(out), "\n", 2)[0])
			if line != "" && filepath.IsAbs(line) {
				if fi, err := env.FS.Lstat(line); err == nil && !fi.Link {
					return []string{filepath.Clean(line)}
				}
			}
		}
	}
	seen := map[string]bool{}
	var out []string
	for _, tpl := range loc.Templates(env.GOOS) {
		p, ok := env.Expand(tpl)
		if !ok {
			continue
		}
		var matches []string
		if strings.ContainsAny(p, "*?[") {
			matches = fsys.Glob(env.FS, p)
		} else if fi, err := env.FS.Lstat(p); err == nil && !fi.Link {
			matches = []string{p}
		}
		for _, m := range matches {
			if fi, err := env.FS.Lstat(m); err != nil || fi.Link {
				continue
			}
			if !seen[m] {
				seen[m] = true
				out = append(out, m)
			}
		}
	}
	return out
}

// removeGenericOverlaps drops entries of Generic groups that equal, contain,
// or sit inside a path claimed by a specific location, to avoid counting
// (or deleting) the same bytes twice.
func removeGenericOverlaps(groups []*Group) {
	var specific []string
	for _, g := range groups {
		if g.Loc.Generic {
			continue
		}
		for _, e := range g.Entries {
			if e.Path != "" {
				specific = append(specific, filepath.Clean(e.Path))
			}
		}
	}
	sep := string(filepath.Separator)
	overlaps := func(p string) bool {
		for _, sp := range specific {
			if p == sp || strings.HasPrefix(sp, p+sep) || strings.HasPrefix(p, sp+sep) {
				return true
			}
		}
		return false
	}
	for _, g := range groups {
		if !g.Loc.Generic {
			continue
		}
		var kept []Entry
		for _, e := range g.Entries {
			if e.Path == "" || !overlaps(filepath.Clean(e.Path)) {
				kept = append(kept, e)
			}
		}
		g.Entries = kept
	}
}

// Items converts selected entries into clean items. Info entries are
// skipped. Entries sharing a command collapse into one item whose estimate
// is the sum of theirs.
func Items(g Group, entries []Entry, apparent bool) []clean.Item {
	var out []clean.Item
	cmdIdx := map[string]int{}
	for _, e := range entries {
		switch e.Method {
		case MethodInfo:
			continue
		case MethodCommand:
			key := e.Native.String()
			if i, ok := cmdIdx[key]; ok {
				out[i].Estimate += e.Bytes(apparent)
				continue
			}
			cmdIdx[key] = len(out)
			out = append(out, clean.Item{ID: e.ID, Label: g.Loc.Name, Native: e.Native, Estimate: e.Bytes(apparent)})
		default:
			it := clean.Item{
				ID: e.ID, Label: g.Loc.Name + " · " + e.Label, Path: e.Path,
				Estimate: e.Bytes(apparent), PermanentOnly: g.Loc.PermanentOnly,
			}
			if e.Info.Ino != 0 || e.Info.Mode != 0 {
				info := e.Info
				it.Expect = &info
			}
			out = append(out, it)
		}
	}
	return out
}
