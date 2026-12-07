package hunt

import (
	"context"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/owenqwenstarsky/storeman/internal/fsys"
	"github.com/owenqwenstarsky/storeman/internal/safety"
	"github.com/owenqwenstarsky/storeman/internal/scan"
)

// Artifact is one regenerable directory inside a project.
type Artifact struct {
	Path      string
	RuleID    string
	Ecosystem string
	Risk      safety.Risk
	Info      fsys.FileInfo // identity at scan time
	Usage     scan.Usage
	Sized     bool
}

// Project groups the artifacts found under one project root.
type Project struct {
	Root      string
	Artifacts []Artifact
	// LastActivity is the newest modification time of the project's own
	// files (artifacts and VCS internals excluded, git HEAD/reflog included).
	LastActivity   time.Time
	ActivityDone   bool
	ActivityApprox bool // file budget exhausted; time is a lower bound
}

// Bytes returns the total size of all artifacts.
func (p Project) Bytes(apparent bool) int64 {
	var n int64
	for _, a := range p.Artifacts {
		n += a.Usage.Bytes(apparent)
	}
	return n
}

// Shared returns bytes in hard-linked files that may not be freed.
func (p Project) Shared() int64 {
	var n int64
	for _, a := range p.Artifacts {
		n += a.Usage.Shared
	}
	return n
}

// Sized reports whether every artifact has been measured.
func (p Project) Sized() bool {
	for _, a := range p.Artifacts {
		if !a.Sized {
			return false
		}
	}
	return true
}

// Ecosystems returns the distinct ecosystems in order of appearance.
func (p Project) Ecosystems() []string {
	seen := map[string]bool{}
	var out []string
	for _, a := range p.Artifacts {
		if !seen[a.Ecosystem] {
			seen[a.Ecosystem] = true
			out = append(out, a.Ecosystem)
		}
	}
	return out
}

// MaxRisk returns the highest risk among artifacts.
func (p Project) MaxRisk() safety.Risk {
	r := safety.Safe
	for _, a := range p.Artifacts {
		if a.Risk > r {
			r = a.Risk
		}
	}
	return r
}

// Options configure a hunt.
type Options struct {
	Roots         []string
	Rules         []Rule
	Exclude       *scan.Excludes
	Threads       int
	OneFileSystem bool
	ExtraDevs     []uint64
	// Home is never used as a project root (dotfile repos would otherwise
	// swallow every project).
	Home string
	// ActivityBudget caps files examined per project for last activity.
	ActivityBudget int
}

// Hunter runs a hunt and exposes live, thread-safe snapshots.
type Hunter struct {
	fs       fsys.FS
	opts     Options
	det      *Detector
	Progress *scan.Progress

	mu       sync.Mutex
	projects map[string]*Project
	order    []string
	removed  map[string]bool

	gitDirs      sync.Map // dir -> true when it contains .git
	manifestDirs sync.Map // dir -> true when it contains a project manifest
	manifests    map[string]bool
	markerGlobs  []string // glob parent markers such as *.csproj
	roots        map[string]bool

	done    atomic.Bool
	elapsed atomic.Int64
}

// New creates a hunter.
func New(f fsys.FS, opts Options) *Hunter {
	if opts.ActivityBudget <= 0 {
		opts.ActivityBudget = 20000
	}
	h := &Hunter{
		fs:        f,
		opts:      opts,
		det:       NewDetector(opts.Rules),
		Progress:  &scan.Progress{},
		projects:  map[string]*Project{},
		removed:   map[string]bool{},
		roots:     map[string]bool{},
		manifests: manifestNames(opts.Rules),
	}
	for _, r := range opts.Rules {
		for _, m := range r.ParentMarkers {
			if hasMeta(m) {
				h.markerGlobs = append(h.markerGlobs, m)
			}
		}
	}
	for _, r := range opts.Roots {
		h.roots[filepath.Clean(r)] = true
	}
	return h
}

// Done reports whether Run has finished.
func (h *Hunter) Done() bool { return h.done.Load() }

// Elapsed returns the duration of a finished run.
func (h *Hunter) Elapsed() time.Duration { return time.Duration(h.elapsed.Load()) }

type found struct {
	project string
	idx     int
}

// Run performs discovery, sizing and activity measurement. It blocks until
// complete or ctx is cancelled.
func (h *Hunter) Run(ctx context.Context) {
	start := time.Now()
	defer func() {
		h.elapsed.Store(int64(time.Since(start)))
		h.done.Store(true)
	}()
	threads := scan.Threads(h.opts.Threads)

	sizeCh := make(chan found, 1024)
	actCh := make(chan string, 1024)
	var workers sync.WaitGroup
	sizeWorkers := max(2, threads/8)
	for i := 0; i < sizeWorkers; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for f := range sizeCh {
				h.size(ctx, f, max(2, threads/sizeWorkers))
			}
		}()
	}
	for i := 0; i < 4; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for root := range actCh {
				h.activity(ctx, root)
			}
		}()
	}

	opts := scan.Options{
		Threads:       threads,
		OneFileSystem: h.opts.OneFileSystem,
		ExtraDevs:     h.opts.ExtraDevs,
		Exclude:       h.opts.Exclude,
		Progress:      h.Progress,
	}
	scan.Walk(ctx, h.fs, h.opts.Roots, opts, func(dir string, entries []fsys.DirEntry) []string {
		own := names(entries)
		isProject := own[".git"]
		if own[".git"] {
			h.gitDirs.Store(dir, true)
		}
		for _, e := range entries {
			if h.manifests[e.Name] {
				h.manifestDirs.Store(dir, true)
				isProject = true
				break
			}
		}
		if !isProject && own.anyMatch(h.markerGlobs) {
			isProject = true
		}
		// A directory that is itself a project (repository or manifest)
		// is never an artifact, even if it happens to contain a marker
		// such as CMakeCache.txt from an in-source build.
		if !h.roots[dir] && !isProject && dir != h.opts.Home {
			parent := func() nameSet {
				es, _ := h.fs.ReadDir(filepath.Dir(dir))
				return names(es)
			}
			if r := h.det.MatchSelf(filepath.Base(dir), own, parent); r != nil {
				h.record(dir, r, sizeCh, actCh)
				return nil
			}
		}
		// Children of the home directory are global tool folders (~/.gradle,
		// ~/.expo, ~/bin, ...), not project artifacts, even when a stray
		// manifest sits in home. Still descend into them.
		atHome := h.opts.Home != "" && dir == h.opts.Home
		var descend []string
		for _, e := range entries {
			if !e.IsDir() || vcsDirs[e.Name] {
				continue
			}
			if atHome {
				descend = append(descend, e.Name)
				continue
			}
			if r := h.det.MatchChild(e.Name, own); r != nil {
				h.record(filepath.Join(dir, e.Name), r, sizeCh, actCh)
				continue
			}
			descend = append(descend, e.Name)
		}
		return descend
	})
	close(sizeCh)
	close(actCh)
	workers.Wait()
}

func (h *Hunter) record(path string, r *Rule, sizeCh chan<- found, actCh chan<- string) {
	root := h.projectRoot(filepath.Dir(path))
	h.mu.Lock()
	p, ok := h.projects[root]
	if !ok {
		p = &Project{Root: root}
		h.projects[root] = p
		h.order = append(h.order, root)
	}
	p.Artifacts = append(p.Artifacts, Artifact{Path: path, RuleID: r.ID, Ecosystem: r.Ecosystem, Risk: r.Risk})
	idx := len(p.Artifacts) - 1
	h.mu.Unlock()
	sizeCh <- found{project: root, idx: idx}
	if !ok {
		actCh <- root
	}
}

// projectRoot picks the nearest ancestor (within the scan roots) that
// contains .git; failing that, the nearest containing a project manifest;
// failing that, the artifact's parent. Home is never used.
func (h *Hunter) projectRoot(parent string) string {
	manifestRoot := ""
	cur := parent
	for {
		if cur != h.opts.Home {
			if _, ok := h.gitDirs.Load(cur); ok {
				return cur
			}
			if _, ok := h.manifestDirs.Load(cur); ok && manifestRoot == "" {
				manifestRoot = cur
			}
		}
		if h.roots[cur] {
			break
		}
		next := filepath.Dir(cur)
		if next == cur {
			break
		}
		cur = next
	}
	if manifestRoot != "" {
		return manifestRoot
	}
	return parent
}

// extraManifests mark project roots for ecosystems whose rules have no
// parent markers (e.g. Python caches).
var extraManifests = []string{
	"pyproject.toml", "setup.py", "setup.cfg", "requirements.txt", "Pipfile", "poetry.lock",
	"go.mod", "Gemfile", "deno.json", "CMakeLists.txt", "Makefile.toml",
}

func manifestNames(rules []Rule) map[string]bool {
	m := map[string]bool{}
	for _, r := range rules {
		for _, p := range r.ParentMarkers {
			if !hasMeta(p) {
				m[p] = true
			}
		}
	}
	for _, n := range extraManifests {
		m[n] = true
	}
	return m
}

func (h *Hunter) size(ctx context.Context, f found, threads int) {
	h.mu.Lock()
	path := h.projects[f.project].Artifacts[f.idx].Path
	h.mu.Unlock()
	// Record identity (incl. the Windows file id) so deletion can verify
	// the path still refers to the same directory.
	info, _ := fsys.Identity(h.fs, path)
	u := scan.Size(ctx, h.fs, path, scan.Options{
		Threads:       threads,
		OneFileSystem: true,
		Progress:      &scan.Progress{},
	})
	h.Progress.Bytes.Add(u.Disk)
	h.mu.Lock()
	a := &h.projects[f.project].Artifacts[f.idx]
	a.Info = info
	a.Usage = u
	a.Sized = ctx.Err() == nil
	h.mu.Unlock()
}

// noiseFiles are touched by the OS merely browsing a folder.
var noiseFiles = map[string]bool{".DS_Store": true, "Thumbs.db": true, "desktop.ini": true, ".localized": true}

func (h *Hunter) activity(ctx context.Context, root string) {
	var newest atomic.Int64
	bump := func(t time.Time) {
		n := t.UnixNano()
		for {
			cur := newest.Load()
			if n <= cur || newest.CompareAndSwap(cur, n) {
				return
			}
		}
	}
	for _, sig := range []string{"HEAD", filepath.Join("logs", "HEAD"), "ORIG_HEAD"} {
		if fi, err := h.fs.Lstat(filepath.Join(root, ".git", sig)); err == nil && !fi.IsDir() {
			bump(fi.ModTime)
		}
	}
	var budget atomic.Int64
	budget.Store(int64(h.opts.ActivityBudget))
	var exhausted atomic.Bool
	wctx, cancel := context.WithCancel(ctx)
	defer cancel()
	scan.Walk(wctx, h.fs, []string{root}, scan.Options{Threads: 4, OneFileSystem: true, Exclude: h.opts.Exclude, Progress: &scan.Progress{}},
		func(dir string, entries []fsys.DirEntry) []string {
			own := names(entries)
			if dir != root && h.det.hasInsideMarker(own) {
				return nil
			}
			var descend []string
			for _, e := range entries {
				if e.IsDir() {
					if vcsDirs[e.Name] || h.det.MatchChild(e.Name, own) != nil {
						continue
					}
					descend = append(descend, e.Name)
					continue
				}
				if noiseFiles[e.Name] {
					continue
				}
				if budget.Add(-1) < 0 {
					exhausted.Store(true)
					cancel()
					return nil
				}
				if fi, err := h.fs.Lstat(filepath.Join(dir, e.Name)); err == nil {
					bump(fi.ModTime)
				}
			}
			return descend
		})
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.projects[root]
	if n := newest.Load(); n > 0 {
		p.LastActivity = time.Unix(0, n)
	}
	p.ActivityApprox = exhausted.Load()
	p.ActivityDone = ctx.Err() == nil
}

// Snapshot returns a deep copy of the current projects in discovery order,
// omitting artifacts marked removed.
func (h *Hunter) Snapshot() []Project {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]Project, 0, len(h.order))
	for _, root := range h.order {
		p := *h.projects[root]
		arts := make([]Artifact, 0, len(p.Artifacts))
		for _, a := range p.Artifacts {
			if !h.removed[a.Path] {
				arts = append(arts, a)
			}
		}
		if len(arts) == 0 {
			continue
		}
		p.Artifacts = arts
		out = append(out, p)
	}
	return out
}

// MarkRemoved hides artifacts (e.g. after they were deleted).
func (h *Hunter) MarkRemoved(paths ...string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, p := range paths {
		h.removed[p] = true
	}
}

// SortBy orders projects.
type SortBy int

const (
	SortSize SortBy = iota
	SortAge
	SortPath
)

func (s SortBy) String() string {
	return [...]string{"size", "age", "path"}[s]
}

// Filter narrows a snapshot.
type Filter struct {
	OlderThan time.Duration
	MinSize   int64
	Text      string
	Apparent  bool
	Sort      SortBy
	// Strict (used for unattended deletion) also drops projects whose idle
	// time is not fully known: activity unmeasured, cut short by the file
	// budget, or no dated files at all. Only applies when OlderThan > 0.
	Strict bool
}

// Apply filters and sorts projects. Projects whose activity is not yet
// known are kept so results do not flicker while scanning.
func (f Filter) Apply(ps []Project, now time.Time) []Project {
	var out []Project
	for _, p := range ps {
		if f.OlderThan > 0 && p.ActivityDone && !p.LastActivity.IsZero() && now.Sub(p.LastActivity) < f.OlderThan {
			continue
		}
		if f.Strict && f.OlderThan > 0 && (!p.ActivityDone || p.ActivityApprox || p.LastActivity.IsZero()) {
			continue
		}
		if p.Sized() && p.Bytes(f.Apparent) < f.MinSize {
			continue
		}
		if f.Text != "" && !containsFold(p.Root, f.Text) && !containsAnyFold(p.Ecosystems(), f.Text) {
			continue
		}
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool {
		switch f.Sort {
		case SortAge:
			return out[i].LastActivity.Before(out[j].LastActivity)
		case SortPath:
			return out[i].Root < out[j].Root
		default:
			return out[i].Bytes(f.Apparent) > out[j].Bytes(f.Apparent)
		}
	})
	return out
}
