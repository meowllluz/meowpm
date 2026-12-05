package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// autorun — явный запуск «хуков» (кеши, initramfs), которые meow сам никогда
// не выполняет. Транзакции только складывают список долгов в hooks.pending,
// а пользователь решает, когда их гасить: `meow autorun`.

type hookState struct {
	Hooks []string `json:"hooks"`
	Kvers []string `json:"kvers,omitempty"`
	Since string   `json:"since,omitempty"` // время первого долга, для отчёта
}

// Порядок важен: линкерный кеш → initramfs (ему нужны свежие модули) → кеши
// приложений.
var hookOrder = []string{
	"ldconfig", "dracut", "ca", "fonts", "udev",
	"desktop", "gschema", "icons", "mime",
}

func hookStatePath() string { return filepath.Join(dbDir, "hooks.pending") }

func loadHookState() (*hookState, error) {
	data, err := os.ReadFile(hookStatePath())
	if err != nil {
		if os.IsNotExist(err) {
			return &hookState{}, nil
		}
		return nil, err
	}
	var st hookState
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

func (st *hookState) save() error {
	// canonical order, чтобы hooks.pending читался как осмысленный список
	var ordered []string
	for _, k := range hookOrder {
		for _, h := range st.Hooks {
			if h == k {
				ordered = append(ordered, h)
				break
			}
		}
	}
	st.Hooks = ordered
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(hookStatePath(), data)
}

func (st *hookState) clear() {
	_ = os.Remove(hookStatePath())
}

func appendUnique(list []string, v string) []string {
	for _, s := range list {
		if s == v {
			return list
		}
	}
	return append(list, v)
}

// detectHooks решает, какие кеши испортились после этой транзакции, и для
// каких версий ядра надо пересобрать initramfs.
func detectHooks(pkgs []*Pkg) (hooks []string, kvers []string) {
	add := func(k string) { hooks = appendUnique(hooks, k) }
	for _, p := range pkgs {
		if kernelRe.MatchString(p.Pkgname) {
			add("dracut")
			for path := range p.Files {
				rest, ok := strings.CutPrefix(path, "/usr/lib/modules/")
				if !ok {
					continue
				}
				if i := strings.IndexByte(rest, '/'); i > 0 {
					kvers = appendUnique(kvers, rest[:i])
				}
			}
		}
		switch {
		case strings.HasPrefix(p.Pkgname, "font-"),
			strings.HasPrefix(p.Pkgname, "ttf-"),
			strings.Contains(p.Pkgname, "-font-"):
			add("fonts")
		}
		for path := range p.Files {
			switch {
			case strings.HasPrefix(path, "/usr/lib/") && strings.Contains(filepath.Base(path), ".so"):
				add("ldconfig")
			case strings.HasPrefix(path, "/etc/ssl/certs"):
				add("ca")
			case strings.HasPrefix(path, "/usr/lib/udev/rules.d/") && strings.HasSuffix(path, ".rules"):
				add("udev")
			case strings.HasSuffix(path, ".desktop"):
				add("desktop")
			case strings.HasSuffix(path, ".gschema.xml"):
				add("gschema")
			case strings.HasPrefix(path, "/usr/share/icons/"):
				add("icons")
			case strings.HasSuffix(path, ".mime.xml"):
				add("mime")
			}
		}
	}
	return hooks, kvers
}

// recordHooks копит долги после транзакции. Молча: ошибки записи не должны
// валить установку.
func recordHooks(pkgs []*Pkg) {
	hooks, kvers := detectHooks(pkgs)
	if len(hooks) == 0 && len(kvers) == 0 {
		return
	}
	st, err := loadHookState()
	if err != nil {
		st = &hookState{}
	}
	for _, h := range hooks {
		st.Hooks = appendUnique(st.Hooks, h)
	}
	for _, k := range kvers {
		st.Kvers = appendUnique(st.Kvers, k)
	}
	if st.Since == "" {
		st.Since = time.Now().UTC().Format(time.RFC3339)
	}
	_ = st.save()
}

// resolveBin ищет бинарник в PATH, затем в sbin-каталогах (под doas PATH
// бывает урезан, а ldconfig живёт в /sbin). extraBinDirs — переменная, чтобы
// тесты не исполнили настоящую команду на хосте.
var extraBinDirs = []string{"/sbin", "/usr/sbin", "/usr/bin", "/bin"}

func resolveBin(name string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	for _, dir := range extraBinDirs {
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// latestKver — старшее ядро в /usr/lib/modules, если транзакция не сказала
// точнее (метапакет linux своих файлов не несёт).
func latestKver() string {
	ents, err := os.ReadDir(rootJoin("/usr/lib/modules"))
	if err != nil {
		return ""
	}
	var vers []string
	for _, e := range ents {
		if e.IsDir() {
			vers = append(vers, e.Name())
		}
	}
	if len(vers) == 0 {
		return ""
	}
	sort.Slice(vers, func(i, j int) bool { return CompareVersions(vers[i], vers[j]) < 0 })
	return vers[len(vers)-1]
}

func initramfsTarget(kver string) string {
	named := rootJoin("/boot/initramfs-" + kver + ".img")
	if _, err := os.Stat(named); err == nil {
		return named
	}
	// макет установщика: hostonly-образ с фиксированным именем, на него
	// ссылается /boot/loader/entries/meow.conf
	fixed := rootJoin("/boot/initramfs.img")
	if fi, err := os.Lstat(fixed); err == nil && fi.Size() > 0 {
		return fixed
	}
	return named
}

func iconThemeDirs() []string {
	base := rootJoin("/usr/share/icons")
	ents, err := os.ReadDir(base)
	if err != nil {
		return nil
	}
	var dirs []string
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(base, e.Name())
		if _, err := os.Stat(filepath.Join(dir, "index.theme")); err == nil {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// hookCmds возвращает команды хука в порядке выполнения.
func hookCmds(key string, st *hookState) [][]string {
	switch key {
	case "ldconfig":
		return [][]string{{"ldconfig"}}
	case "ca":
		return [][]string{{"update-ca-certificates"}}
	case "fonts":
		return [][]string{{"fc-cache", "-f"}}
	case "udev":
		return [][]string{{"udevadm", "control", "--reload-rules"}}
	case "desktop":
		return [][]string{{"update-desktop-database", "-q", "/usr/share/applications"}}
	case "gschema":
		return [][]string{{"glib-compile-schemas", "/usr/share/glib-2.0/schemas"}}
	case "mime":
		return [][]string{{"update-mime-database", "/usr/share/mime"}}
	case "icons":
		var cmds [][]string
		for _, dir := range iconThemeDirs() {
			cmds = append(cmds, []string{"gtk-update-icon-cache", "-q", "-t", "-f", dir})
		}
		return cmds
	case "dracut":
		vers := st.Kvers
		if len(vers) == 0 {
			if k := latestKver(); k != "" {
				vers = []string{k}
			}
		}
		var cmds [][]string
		for _, kver := range vers {
			cmds = append(cmds,
				[]string{"depmod", "-a", kver},
				[]string{"dracut", "--force", initramfsTarget(kver), kver},
			)
		}
		return cmds
	}
	return nil
}

func hookTitle(key string) string {
	switch key {
	case "ldconfig":
		return "ldconfig — кеш разделяемых библиотек"
	case "dracut":
		return "dracut — initramfs + depmod"
	case "ca":
		return "update-ca-certificates — корневые сертификаты"
	case "fonts":
		return "fc-cache — кеш шрифтов"
	case "udev":
		return "udevadm — правила устройств"
	case "desktop":
		return "update-desktop-database — .desktop"
	case "gschema":
		return "glib-compile-schemas — схемы glib"
	case "icons":
		return "gtk-update-icon-cache — кеш иконок"
	case "mime":
		return "update-mime-database — mime-база"
	}
	return key
}

func cmdAutorun(cfg *Config, args []string) error {
	dryRun := false
	all := false
	for _, a := range args {
		switch a {
		case "-n", "--dry-run":
			dryRun = true
		case "--all":
			all = true
		default:
			return fmt.Errorf("usage: meow autorun [-n|--dry-run] [--all]")
		}
	}

	st, err := loadHookState()
	if err != nil {
		return err
	}

	if rootDir != "" {
		// под alt-root хуки трогали бы хост — только показываем
		dryRun = true
		fmt.Fprintln(os.Stderr, "alt-root: хуки не выполняются, показываю команды")
	}

	var todo []string
	if all {
		todo = append(todo, hookOrder...)
	} else {
		for _, k := range hookOrder {
			for _, h := range st.Hooks {
				if h == k {
					todo = append(todo, k)
					break
				}
			}
		}
	}
	if len(todo) == 0 {
		fmt.Fprintln(os.Stderr, "meow: нет отложенных хуков")
		return nil
	}

	if os.Geteuid() != 0 && !dryRun {
		fmt.Fprintf(os.Stderr, "warning: не root — %s часть хуков не сможет писать\n", cfg.Escalator)
	}

	failed := []string{}
	ran := 0
	for i, key := range todo {
		cmds := hookCmds(key, st)
		if len(cmds) == 0 {
			fmt.Fprintf(os.Stderr, "[autorun %d/%d] skip %s: нет целей\n", i+1, len(todo), key)
			continue
		}
		fmt.Fprintf(os.Stderr, "[autorun %d/%d] %s\n", i+1, len(todo), hookTitle(key))
		hookFailed := false
		for _, c := range cmds {
			bin := resolveBin(c[0])
			if bin == "" {
				fmt.Fprintf(os.Stderr, "  skip: %s не установлен\n", c[0])
				continue
			}
			line := strings.Join(c, " ")
			if dryRun {
				fmt.Println(line)
				continue
			}
			cmd := exec.Command(bin, c[1:]...)
			cmd.Stdout = os.Stderr
			cmd.Stderr = os.Stderr
			if err := cmd.Run(); err != nil {
				fmt.Fprintf(os.Stderr, "  fail: %s: %v\n", line, err)
				hookFailed = true
				break
			}
			ran++
		}
		if hookFailed {
			failed = append(failed, key)
		}
	}

	if dryRun {
		return nil
	}

	if len(failed) == 0 {
		st.clear()
		fmt.Fprintf(os.Stderr, "autorun: готово, выполнено команд: %d\n", ran)
		return nil
	}
	// провалившиеся хуки остаются в очереди на следующий заход
	st.Hooks = failed
	if err := st.save(); err != nil {
		return err
	}
	return fmt.Errorf("autorun: не выполнено: %s", strings.Join(failed, ", "))
}
