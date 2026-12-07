package format

import (
	"testing"
	"time"
)

func TestBytes(t *testing.T) {
	cases := map[int64]string{
		0:               "0 B",
		1023:            "1023 B",
		1024:            "1.00 KiB",
		1536:            "1.50 KiB",
		10 * 1 << 20:    "10.0 MiB",
		150 * (1 << 30): "150 GiB",
		-2048:           "-2.00 KiB",
	}
	for in, want := range cases {
		if got := Bytes(in); got != want {
			t.Errorf("Bytes(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestParseBytes(t *testing.T) {
	cases := map[string]int64{
		"500":    500,
		"10MB":   10_000_000,
		"10MiB":  10 << 20,
		"10m":    10 << 20,
		"1.5GiB": 3 << 29,
		"2 g":    2 << 30,
		"1kb":    1000,
	}
	for in, want := range cases {
		got, err := ParseBytes(in)
		if err != nil || got != want {
			t.Errorf("ParseBytes(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "MB", "10XB", "abc"} {
		if _, err := ParseBytes(bad); err == nil {
			t.Errorf("ParseBytes(%q) expected error", bad)
		}
	}
}

func TestParseAge(t *testing.T) {
	cases := map[string]time.Duration{
		"14d": 14 * day,
		"2w":  2 * week,
		"3mo": 3 * month,
		"1y":  year,
		"36h": 36 * time.Hour,
		"0":   0,
	}
	for in, want := range cases {
		got, err := ParseAge(in)
		if err != nil || got != want {
			t.Errorf("ParseAge(%q) = %v, %v; want %v", in, got, err, want)
		}
		if in != "36h" {
			back, _ := ParseAge(AgeFlag(got))
			if back != got {
				t.Errorf("AgeFlag round trip for %q failed: %q", in, AgeFlag(got))
			}
		}
	}
	for _, bad := range []string{"", "x", "-3d", "3q"} {
		if _, err := ParseAge(bad); err == nil {
			t.Errorf("ParseAge(%q) expected error", bad)
		}
	}
}

func TestAge(t *testing.T) {
	cases := map[time.Duration]string{
		30 * time.Second: "now",
		5 * time.Minute:  "5m",
		3 * time.Hour:    "3h",
		4 * day:          "4d",
		3 * week:         "3w",
		5 * month:        "5mo",
		2 * year:         "2y",
	}
	for in, want := range cases {
		if got := Age(in); got != want {
			t.Errorf("Age(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestPaths(t *testing.T) {
	if got := TildePath("/Users/a/code/x", "/Users/a"); got != "~/code/x" {
		t.Errorf("TildePath = %q", got)
	}
	if got := TildePath("/Users/ab", "/Users/a"); got != "/Users/ab" {
		t.Errorf("TildePath prefix confusion: %q", got)
	}
	if got := ExpandTilde("~/code", "/Users/a"); got != "/Users/a/code" {
		t.Errorf("ExpandTilde = %q", got)
	}
	if got := Truncate("abcdefghij", 7); len([]rune(got)) != 7 {
		t.Errorf("Truncate length wrong: %q", got)
	}
}
