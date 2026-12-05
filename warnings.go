package main

import (
	"fmt"
	"os"
	"regexp"
)

// Void ставит ядра как linux6.12 / linux6.1, метапакет — linux, есть и linux-lts
var kernelRe = regexp.MustCompile(`^linux([0-9]+(\.[0-9]+)*)?$|^linux-lts$`)

// что именно протухло после транзакции — по ключу хука
var hookWarn = map[string]string{
	"ldconfig": "warning: libs updated",
	"dracut":   "warning: kernel updated",
	"fonts":    "warning: fonts updated",
	"ca":       "warning: ca certs updated",
	"udev":     "warning: udev rules updated",
	"desktop":  "warning: desktop db stale",
	"gschema":  "warning: glib schemas stale",
	"icons":    "warning: icon cache stale",
	"mime":     "warning: mime db stale",
}

// emitWarnings prints small orange warnings to stderr (or logf if not a tty).
// Lowercase, no bold. ESCALATOR из конфига подставляется как есть.
// Список хуков считает detectHooks — тот же, что исполняет `meow autorun`,
// поэтому подсказка и autorun не расходятся.
func emitWarnings(cfg *Config, pkgs []*Pkg, logf *os.File) {
	hooks, _ := detectHooks(pkgs)
	if len(hooks) == 0 {
		return
	}
	useColor := isatty(os.Stderr.Fd())
	w := os.Stderr
	if !useColor {
		w = logf
	}
	if w == nil {
		return
	}
	say := func(msg string) {
		if useColor {
			fmt.Fprintf(w, "\033[38;5;208m%s\033[0m\n", msg)
		} else {
			fmt.Fprintln(w, msg)
		}
	}
	for _, key := range hookOrder {
		for _, h := range hooks {
			if h == key {
				say(hookWarn[key])
				break
			}
		}
	}
	say("run: " + cfg.Escalator + " meow autorun")
}
