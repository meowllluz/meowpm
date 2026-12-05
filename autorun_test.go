package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDetectHooks(t *testing.T) {
	pkgs := []*Pkg{
		{
			Pkgname: "linux6.12",
			Files: map[string]FileInfo{
				"/usr/lib/modules/6.12.1_1/kernel/drivers/net/net.ko": {},
				"/boot/vmlinuz-6.12.1_1":                              {},
			},
		},
		{
			Pkgname: "glibc",
			Files: map[string]FileInfo{
				"/usr/lib/libc.so.6":                   {},
				"/usr/lib/gconv/gconv-modules":         {},
				"/usr/share/icons/hicolor/index.theme": {},
			},
		},
		{
			Pkgname: "font-dejavu",
			Files:   map[string]FileInfo{"/usr/share/fonts/dejavu.ttf": {}},
		},
	}
	hooks, kvers := detectHooks(pkgs)

	want := map[string]bool{"dracut": false, "ldconfig": false, "icons": false, "fonts": false}
	for _, h := range hooks {
		if _, ok := want[h]; !ok {
			t.Errorf("unexpected hook %q", h)
		}
		want[h] = true
	}
	for k, v := range want {
		if !v {
			t.Errorf("hook %q not detected", k)
		}
	}
	if len(kvers) != 1 || kvers[0] != "6.12.1_1" {
		t.Fatalf("kvers = %v, want [6.12.1_1]", kvers)
	}

	// не должно быть ложных срабатываний на /usr/lib без .so
	h2, _ := detectHooks([]*Pkg{{Pkgname: "x", Files: map[string]FileInfo{
		"/usr/lib/python3.12/site.py": {},
	}}})
	for _, h := range h2 {
		if h == "ldconfig" {
			t.Fatal("ldconfig triggered by a non-.so /usr/lib file")
		}
	}
}

func TestHookStateRoundTrip(t *testing.T) {
	old := dbDir
	dbDir = t.TempDir()
	defer func() { dbDir = old }()

	st := &hookState{Hooks: []string{"mime", "ldconfig", "dracut"}, Kvers: []string{"6.12.1_1"}}
	if err := st.save(); err != nil {
		t.Fatal(err)
	}
	got, err := loadHookState()
	if err != nil {
		t.Fatal(err)
	}
	// save() приводит к каноническому порядку
	want := []string{"ldconfig", "dracut", "mime"}
	if len(got.Hooks) != len(want) {
		t.Fatalf("hooks = %v, want %v", got.Hooks, want)
	}
	for i := range want {
		if got.Hooks[i] != want[i] {
			t.Fatalf("hooks = %v, want %v", got.Hooks, want)
		}
	}
	if len(got.Kvers) != 1 || got.Kvers[0] != "6.12.1_1" {
		t.Fatalf("kvers = %v", got.Kvers)
	}
	got.clear()
	if st2, err := loadHookState(); err != nil || len(st2.Hooks) != 0 {
		t.Fatalf("clear() did not remove state: %v %v", st2, err)
	}
}

func TestRecordHooksMerges(t *testing.T) {
	old := dbDir
	dbDir = t.TempDir()
	defer func() { dbDir = old }()

	recordHooks([]*Pkg{{Pkgname: "glibc", Files: map[string]FileInfo{"/usr/lib/libc.so.6": {}}}})
	recordHooks([]*Pkg{{Pkgname: "font-x", Files: map[string]FileInfo{"/usr/share/fonts/x.ttf": {}}}})
	st, err := loadHookState()
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Hooks) != 2 || st.Hooks[0] != "ldconfig" || st.Hooks[1] != "fonts" {
		t.Fatalf("hooks = %v, want [ldconfig fonts]", st.Hooks)
	}
	if st.Since == "" {
		t.Fatal("Since not set")
	}
}

func TestDracutCmdsAltRoot(t *testing.T) {
	old := rootDir
	rootDir = t.TempDir()
	defer func() { rootDir = old }()

	st := &hookState{Kvers: []string{"6.12.1_1"}}
	cmds := hookCmds("dracut", st)
	if len(cmds) != 2 {
		t.Fatalf("cmds = %v, want depmod + dracut", cmds)
	}
	if cmds[0][0] != "depmod" || cmds[1][0] != "dracut" {
		t.Fatalf("cmds = %v", cmds)
	}
	wantOut := filepath.Join(rootDir, "boot/initramfs-6.12.1_1.img")
	if cmds[1][2] != wantOut {
		t.Fatalf("initramfs out = %q, want %q", cmds[1][2], wantOut)
	}
	// без ядра в /usr/lib/modules команд нет
	if got := hookCmds("dracut", &hookState{}); got != nil {
		t.Fatalf("dracut cmds without kernel = %v, want none", got)
	}
}

func TestIconThemeDirs(t *testing.T) {
	old := rootDir
	rootDir = t.TempDir()
	defer func() { rootDir = old }()

	dir := rootDir + "/usr/share/icons/hicolor"
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/index.theme", []byte("[Icon Theme]"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(rootDir+"/usr/share/icons/junk", 0755); err != nil {
		t.Fatal(err)
	}
	dirs := iconThemeDirs()
	if len(dirs) != 1 || dirs[0] != dir {
		t.Fatalf("dirs = %v, want [%s]", dirs, dir)
	}
}

// заглушка в PATH позволяет проверить реальное исполнение хуков, не трогая хост
func stubHook(t *testing.T, name, body string) string {
	t.Helper()
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	script := "#!/bin/sh\necho \"$@\" > " + marker + "\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	return marker
}

func TestAutorunExecutesHook(t *testing.T) {
	oldDB, oldRoot := dbDir, rootDir
	oldDirs := extraBinDirs
	dbDir = t.TempDir()
	rootDir = "" // реальный прогон: команда берётся только из PATH-заглушки
	extraBinDirs = nil
	defer func() { dbDir, rootDir, extraBinDirs = oldDB, oldRoot, oldDirs }()

	marker := stubHook(t, "fc-cache", "exit 0")
	if err := (&hookState{Hooks: []string{"fonts"}}).save(); err != nil {
		t.Fatal(err)
	}
	if err := cmdAutorun(&Config{Escalator: "doas"}, nil); err != nil {
		t.Fatalf("autorun: %v", err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("hook not executed: %v", err)
	}
	st, err := loadHookState()
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Hooks) != 0 {
		t.Fatalf("state not cleared after success: %v", st.Hooks)
	}
}

func TestAutorunKeepsFailedHook(t *testing.T) {
	oldDB, oldRoot := dbDir, rootDir
	oldDirs := extraBinDirs
	dbDir = t.TempDir()
	rootDir = ""
	extraBinDirs = nil
	defer func() { dbDir, rootDir, extraBinDirs = oldDB, oldRoot, oldDirs }()

	stubHook(t, "fc-cache", "exit 3")
	if err := (&hookState{Hooks: []string{"fonts", "ldconfig"}}).save(); err != nil {
		t.Fatal(err)
	}
	err := cmdAutorun(&Config{Escalator: "doas"}, nil)
	if err == nil {
		t.Fatal("autorun reported success with a failing hook")
	}
	st, err := loadHookState()
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Hooks) != 1 || st.Hooks[0] != "fonts" {
		t.Fatalf("pending hooks = %v, want [fonts] (ldconfig не имеет заглушки → skip)", st.Hooks)
	}
}
