// Package hunt finds regenerable project artifacts (node_modules, target,
// .venv, ...) and groups them by project with a last-activity time.
package hunt

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/owenqwenstarsky/storeman/internal/safety"
)

// Rule describes one kind of project artifact.
type Rule struct {
	ID          string
	Ecosystem   string
	Description string
	// Names are exact directory names. Empty means any name, in which case
	// InsideMarkers is required.
	Names []string
	// ParentMarkers are glob patterns; at least one entry in the artifact's
	// parent directory must match (e.g. "package.json", "*.csproj").
	ParentMarkers []string
	// InsideMarkers are entry names; at least one must exist inside the
	// artifact directory (e.g. "pyvenv.cfg").
	InsideMarkers []string
	// Requires lists extra groups of entry names for InsideMarkers rules;
	// the directory must contain at least one name from every group (e.g.
	// a venv needs bin|Scripts and lib|Lib next to pyvenv.cfg).
	Requires [][]string
	Risk     safety.Risk
	// Disabled rules are off unless explicitly enabled.
	Disabled bool
}

// Validate checks a (possibly user-supplied) rule.
func (r Rule) Validate() error {
	if r.ID == "" {
		return fmt.Errorf("rule is missing an id")
	}
	if len(r.Names) == 0 && len(r.InsideMarkers) == 0 {
		return fmt.Errorf("rule %q needs names or inside_markers", r.ID)
	}
	for _, n := range r.Names {
		if n == "" || strings.ContainsAny(n, `/\`) || n == "." || n == ".." {
			return fmt.Errorf("rule %q has invalid name %q", r.ID, n)
		}
	}
	for _, p := range r.ParentMarkers {
		if _, err := filepath.Match(p, ""); err != nil {
			return fmt.Errorf("rule %q has invalid parent marker %q", r.ID, p)
		}
	}
	return nil
}

// DefaultRules returns the built-in artifact rules.
func DefaultRules() []Rule {
	js := []string{"package.json"}
	gradle := []string{"build.gradle", "build.gradle.kts", "settings.gradle", "settings.gradle.kts"}
	dotnet := []string{"*.csproj", "*.fsproj", "*.vbproj"}
	return []Rule{
		{ID: "node_modules", Ecosystem: "node", Names: []string{"node_modules"}, ParentMarkers: js,
			Description: "npm/yarn/pnpm/bun dependencies"},
		{ID: "js-framework-cache", Ecosystem: "node", ParentMarkers: js,
			Names:       []string{".next", ".nuxt", ".svelte-kit", ".turbo", ".parcel-cache", ".expo", ".docusaurus", ".astro", ".output"},
			Description: "JS framework build caches"},
		{ID: "angular-cache", Ecosystem: "node", Names: []string{".angular"}, ParentMarkers: []string{"angular.json"},
			Description: "Angular CLI cache"},
		{ID: "dist", Ecosystem: "node", Names: []string{"dist"}, ParentMarkers: js, Risk: safety.Caution, Disabled: true,
			Description: "JS build output (may be committed or hand-edited)"},
		{ID: "rust-target", Ecosystem: "rust", Names: []string{"target"}, ParentMarkers: []string{"Cargo.toml"},
			Description: "Cargo build output"},
		{ID: "maven-target", Ecosystem: "java", Names: []string{"target"}, ParentMarkers: []string{"pom.xml"},
			Description: "Maven build output"},
		{ID: "gradle-build", Ecosystem: "java", Names: []string{"build", ".gradle"}, ParentMarkers: gradle,
			Description: "Gradle build output and project cache"},
		{ID: "python-venv", Ecosystem: "python", InsideMarkers: []string{"pyvenv.cfg"}, Risk: safety.Caution,
			Requires:    [][]string{{"bin", "Scripts"}, {"lib", "Lib"}},
			Description: "Python virtual environment (recreate from requirements)"},
		{ID: "python-cache", Ecosystem: "python",
			Names:       []string{"__pycache__", ".pytest_cache", ".mypy_cache", ".ruff_cache", ".tox", ".nox", ".hypothesis", ".pytype"},
			Description: "Python bytecode and tool caches"},
		{ID: "cocoapods", Ecosystem: "swift", Names: []string{"Pods"}, ParentMarkers: []string{"Podfile"},
			Description: "CocoaPods dependencies"},
		{ID: "swiftpm-build", Ecosystem: "swift", Names: []string{".build"}, ParentMarkers: []string{"Package.swift"},
			Description: "Swift Package Manager build output"},
		{ID: "dart", Ecosystem: "dart", Names: []string{".dart_tool", "build"}, ParentMarkers: []string{"pubspec.yaml"},
			Description: "Dart/Flutter tool cache and build output"},
		{ID: "elixir", Ecosystem: "elixir", Names: []string{"_build", "deps"}, ParentMarkers: []string{"mix.exs"},
			Description: "Mix build output and dependencies"},
		{ID: "haskell-stack", Ecosystem: "haskell", Names: []string{".stack-work"}, ParentMarkers: []string{"stack.yaml"},
			Description: "Stack build output"},
		{ID: "haskell-cabal", Ecosystem: "haskell", Names: []string{"dist-newstyle"}, ParentMarkers: []string{"*.cabal", "cabal.project"},
			Description: "Cabal build output"},
		{ID: "zig", Ecosystem: "zig", Names: []string{".zig-cache", "zig-cache", "zig-out"}, ParentMarkers: []string{"build.zig"},
			Description: "Zig build cache and output"},
		{ID: "cmake-build", Ecosystem: "c/c++", InsideMarkers: []string{"CMakeCache.txt"},
			Requires:    [][]string{{"CMakeFiles"}},
			Description: "CMake build directory"},
		{ID: "dotnet", Ecosystem: "dotnet", Names: []string{"bin", "obj"}, ParentMarkers: dotnet, Risk: safety.Caution,
			Description: ".NET build output"},
		{ID: "composer-vendor", Ecosystem: "php", Names: []string{"vendor"}, ParentMarkers: []string{"composer.json"}, Risk: safety.Caution,
			Description: "Composer dependencies"},
		{ID: "terraform", Ecosystem: "terraform", Names: []string{".terraform"}, ParentMarkers: []string{"*.tf"}, Risk: safety.Caution,
			Description: "Terraform providers and modules"},
		{ID: "unity", Ecosystem: "unity", Names: []string{"Library", "Temp", "Obj", "Logs"}, ParentMarkers: []string{"ProjectSettings"}, Risk: safety.Caution,
			Description: "Unity generated folders (Library re-import is slow)"},
		{ID: "godot", Ecosystem: "godot", Names: []string{".godot"}, ParentMarkers: []string{"project.godot"},
			Description: "Godot import cache"},
		{ID: "bazel", Ecosystem: "bazel", Names: []string{"bazel-out", "bazel-bin", "bazel-testlogs"}, ParentMarkers: []string{"WORKSPACE", "WORKSPACE.bazel", "MODULE.bazel"},
			Description: "Bazel output links"},
		{ID: "elm", Ecosystem: "elm", Names: []string{"elm-stuff"}, ParentMarkers: []string{"elm.json"},
			Description: "Elm build cache"},
		{ID: "bower", Ecosystem: "node", Names: []string{"bower_components"}, ParentMarkers: []string{"bower.json"},
			Description: "Bower dependencies"},
	}
}

// Select returns the active rules: defaults (minus disabled ones unless
// enabled by id) plus custom rules. only, if non-empty, restricts to rules
// whose ID or Ecosystem is listed.
func Select(rules []Rule, enable, disable, only []string) []Rule {
	en, dis, on := set(enable), set(disable), set(only)
	var out []Rule
	for _, r := range rules {
		active := !r.Disabled || en[r.ID]
		if dis[r.ID] {
			active = false
		}
		if len(on) > 0 {
			active = on[r.ID] || on[r.Ecosystem]
			if dis[r.ID] {
				active = false
			}
		}
		if active {
			out = append(out, r)
		}
	}
	return out
}

func set(xs []string) map[string]bool {
	m := map[string]bool{}
	for _, x := range xs {
		for _, p := range strings.Split(x, ",") {
			if p = strings.TrimSpace(p); p != "" {
				m[p] = true
			}
		}
	}
	return m
}
