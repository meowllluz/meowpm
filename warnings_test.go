package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// emitWarnings при не-tty пишет в logf — оттуда и читаем.
func captureWarnings(t *testing.T, pkgs []*Pkg) []string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "log")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	emitWarnings(&Config{Escalator: "doas"}, pkgs, f)
	f.Close()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, l := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if l != "" {
			lines = append(lines, l)
		}
	}
	return lines
}

func TestEmitWarningsPerCommand(t *testing.T) {
	pkgs := []*Pkg{
		{Pkgname: "linux6.12", Files: map[string]FileInfo{"/usr/lib/modules/6.12.1_1/kernel/drivers/net/net.ko": {}}},
		{Pkgname: "glibc", Files: map[string]FileInfo{"/usr/lib/libc.so.6": {}}},
	}
	lines := captureWarnings(t, pkgs)
	for _, l := range lines {
		t.Log(l)
	}
	want := []string{
		"warning: libs updated, run: doas ldconfig",
		"warning: kernel updated, run: doas dracut --force",
		"or run them all at once: doas meow autorun",
	}
	if len(lines) != len(want) {
		t.Fatalf("got %d lines, want %d: %v", len(lines), len(want), lines)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Fatalf("line %d = %q, want %q", i, lines[i], want[i])
		}
	}
}

func TestEmitWarningsSingleHookHasNoAutorunHint(t *testing.T) {
	lines := captureWarnings(t, []*Pkg{
		{Pkgname: "font-dejavu", Files: map[string]FileInfo{"/usr/share/fonts/x.ttf": {}}},
	})
	for _, l := range lines {
		t.Log(l)
	}
	if len(lines) != 1 || lines[0] != "warning: fonts updated, run: fc-cache -fv" {
		t.Fatalf("lines = %v", lines)
	}
}

func TestEmitWarningsQuiet(t *testing.T) {
	if lines := captureWarnings(t, []*Pkg{{Pkgname: "x", Files: map[string]FileInfo{"/usr/bin/x": {}}}}); len(lines) != 0 {
		t.Fatalf("expected no warnings, got %v", lines)
	}
}
