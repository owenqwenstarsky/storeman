package config

import (
	"strings"
	"testing"
	"time"

	"github.com/owenqwenstarsky/storeman/internal/catalog"
	"github.com/owenqwenstarsky/storeman/internal/safety"
)

func TestTemplateParsesToDefaults(t *testing.T) {
	cfg, err := Parse([]byte(Template))
	if err != nil {
		t.Fatal(err)
	}
	def := Default()
	if cfg.General != def.General || cfg.Hunt.OlderThan != def.Hunt.OlderThan || cfg.Hunt.MinSize != def.Hunt.MinSize {
		t.Errorf("template differs from defaults: %+v", cfg)
	}
	if cfg.OlderThan() != 14*24*time.Hour || cfg.MinSize() != 1<<20 || !cfg.UseDefaultExcludes() {
		t.Error("parsed helpers wrong")
	}
}

func TestParseCustom(t *testing.T) {
	cfg, err := Parse([]byte(`
[general]
size_mode = "apparent"
[hunt]
older_than = "30d"
default_excludes = false
[[hunt.rule]]
id = "sbt-out"
names = ["out"]
parent_markers = ["build.sbt"]
risk = "caution"
[[hunt.rule]]
id = "node_modules"
ecosystem = "node"
names = ["node_modules"]
[sweep]
disable = ["trash"]
[[sweep.location]]
id = "caps"
name = "Captures"
paths = ["~/Videos/Captures"]
children = true
min_age = "90d"
`))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Apparent() || cfg.UseDefaultExcludes() {
		t.Error("general/hunt flags not parsed")
	}
	rules, _ := cfg.HuntRules()
	var sbt, nm bool
	for _, r := range rules {
		if r.ID == "sbt-out" {
			sbt = r.Risk == safety.Caution && r.Ecosystem == "custom"
		}
		if r.ID == "node_modules" {
			nm = len(r.ParentMarkers) == 0 // overridden: no marker required
		}
	}
	if !sbt || !nm {
		t.Errorf("custom rules wrong: sbt=%v nm=%v", sbt, nm)
	}
	locs := cfg.Locations()
	var caps *catalog.Location
	for i := range locs {
		if locs[i].ID == "trash" {
			t.Error("disabled location still present")
		}
		if locs[i].ID == "caps" {
			caps = &locs[i]
		}
	}
	if caps == nil || caps.Paths["*"][0] != "{home}/Videos/Captures" || caps.MinAge != 90*24*time.Hour {
		t.Errorf("custom location wrong: %+v", caps)
	}
	// Custom entries without an explicit risk default to caution.
	if caps != nil && caps.Risk != safety.Caution {
		t.Errorf("custom location risk = %v, want caution", caps.Risk)
	}
	for _, r := range rules {
		if r.ID == "node_modules" && r.Risk != safety.Caution {
			t.Errorf("custom rule risk = %v, want caution", r.Risk)
		}
	}
}

func TestParseErrors(t *testing.T) {
	bad := map[string]string{
		"unknown key": "[general]\nbogus = 1\n",
		"size mode":   "[general]\nsize_mode = \"huge\"\n",
		"older_than":  "[hunt]\nolder_than = \"soon\"\n",
		"bad rule":    "[[hunt.rule]]\nid = \"x\"\n",
		"info rule":   "[[hunt.rule]]\nid = \"x\"\nnames=[\"y\"]\nrisk=\"info\"\n",
		"bad loc":     "[[sweep.location]]\nid = \"x\"\n",
	}
	for name, src := range bad {
		if _, err := Parse([]byte(src)); err == nil {
			t.Errorf("%s: expected error", name)
		} else if !strings.HasPrefix(err.Error(), "config:") {
			t.Errorf("%s: error should be prefixed: %v", name, err)
		}
	}
}
