package main

import (
	"fmt"
	"os"
	"regexp"
	"strings"
)

// Void ставит ядра как linux6.12 / linux6.1, метапакет — linux, есть и linux-lts
var kernelRe = regexp.MustCompile(`^linux([0-9]+(\.[0-9]+)*)?$|^linux-lts$`)

// что именно протухло после транзакции — по ключу хука.
// %s — эскалатор из pm.conf (doas или sudo).
var hookWarn = map[string]string{
	"ldconfig": "warning: libs updated, run: %s ldconfig",
	"dracut":   "warning: kernel updated, run: %s dracut --force",
	"fonts":    "warning: fonts updated, run: fc-cache -fv",
	"ca":       "warning: ca certs updated, run: %s update-ca-certificates",
	"udev":     "warning: udev rules updated, run: %s udevadm control --reload-rules",
	"desktop":  "warning: desktop db stale, run: update-desktop-database",
	"gschema":  "warning: glib schemas stale, run: glib-compile-schemas /usr/share/glib-2.0/schemas",
	"icons":    "warning: icon cache stale, run: gtk-update-icon-cache",
	"mime":     "warning: mime db stale, run: update-mime-database /usr/share/mime",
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
				msg := hookWarn[key]
				if strings.Contains(msg, "%s") {
					msg = fmt.Sprintf(msg, cfg.Escalator)
				}
				say(msg)
				break
			}
		}
	}
	if len(hooks) > 1 {
		say("or run them all at once: " + cfg.Escalator + " meow autorun")
	}
}
