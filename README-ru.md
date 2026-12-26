# meow

Пакетный менеджер для **Meow Linux** — небольшого дистрибутива на базе Void. Go.
Работает с настоящими пакетами XBPS (`.xbps`) и официальными репозиториями Void, но
распаковывает, удаляет и обновляет их сам, xbps под ним нет.

```
$ meow sync
$ sudo meow install neovim
the following packages will be installed:
  libgcc-14.2.0_3
  luajit-2.1.1736781742_1
  neovim-0.10.2_1
total: 3. proceed? [Y/n]
```

English: [README.md](README.md)

## Команды

| Команда | Что делает |
|---|---|
| `meow sync` | Тянет `<arch>-repodata` из репозиториев, парсит `index.plist`, обновляет кеш |
| `meow install <pkg>...` | Ставит пакет с зависимостями (`-y` без вопроса, `-n` dry run) |
| `meow remove <pkg>...` | Удаляет (`-R` каскад вместе с осиротевшими авто-зависимостями, `--orphans` удалить только сирот, `-n`, `-y`) |
| `meow upgrade` | Обновляет всё до версий из индекса (`-n`) |
| `meow repair` | Доводит прерванную транзакцию по журналу |
| `meow list` | Установленные пакеты |
| `meow search <query>` | Поиск по именам и описаниям в кеше индекса |
| `meow info <pkg>` | Имя, версия, архитектура, описание |
| `meow enable` / `disable <svc>` | runit-сервис `/etc/sv` ↔ `/var/service` (только симлинк, runsvdir сам запускает/останавливает) |
| `meow etc-update` | Слияние конфигов `*.meow-new` (не трогает `/etc/os-release` и `/etc/fastfetch/`) |
| `meow autorun` | Выполняет хуки, накопленные последней транзакцией (`-n` печать, `--all` мимо очереди) |
| `meow clean` | Чистит кеш пакетов и логи старше 30 дней |
| `meow log [txid]` | Список транзакций или лог одной |

`meow --root <path> <cmd>` работает по альтернативному корню (подготовленный каталог
ОС) — удобно тестировать без chroot.

## Как устроено

**Зависимости.** `run_depends` из индекса: имена пакетов, `provides` (в том числе
виртуальные, типа `cmd:awk`), ограничения версий (`awk>=0`, `foo-1.2_1`). Обход
трёхцветный DFS, поэтому порядок топологический, а цикл даёт
`circular dependency: a -> b`. Если подходят несколько провайдеров и выбора нет —
остановка со списком кандидатов, а не угадывание.

**Журнал.** Очередь с фазами пишется в `/var/db/meow/journal.json` до начала
транзакции. Ctrl+C доигрывает текущий пакет и оставляет журнал; `meow repair`
убирает недописанные файлы, повторяет post-install и доигрывает остальное.

**Конфиги.** Отредактированный файл в `/etc` не перезаписывается: новый ложится
рядом как `<file>.meow-new`, `meow etc-update` спрашивает `[r]eplace [k]eep [d]elete`.
При удалении пакета правленый конфиг остаётся как `<file>.meow-save`.

**Целостность.** sha256 из индекса; скачанный `.xbps` переиспользуется только при
совпадении хеша.

**Версии.** `CompareVersions` — порт `xbps_cmpver`: dewey-сегменты плюс ревизия
после `_` (`1.2.3_4` > `1.2.3_1`), `alpha < beta < pre < rc < pl`.

**Никаких триггеров.** За спиной ничего не запускается. Хуки копятся в очереди:

| Хук | Команда |
|---|---|
| `ldconfig` | `ldconfig` |
| `dracut` | `depmod -a <kver>` + `dracut --force` на каждое ядро из транзакции |
| `ca` | `update-ca-certificates` |
| `fonts` | `fc-cache -f` |
| `udev` | `udevadm control --reload-rules` |
| `desktop` | `update-desktop-database -q /usr/share/applications` |
| `gschema` | `glib-compile-schemas /usr/share/glib-2.0/schemas` |
| `icons` | `gtk-update-icon-cache -q -t -f` по каталогам тем |
| `mime` | `update-mime-database /usr/share/mime` |

Транзакция складывает испорченное в `/var/db/meow/hooks.pending` и печатает в stderr
по строке на кеш плюс `or run them all at once: doas meow autorun`. `meow autorun`
выполняет ровно эту очередь: нет бинарника → пропуск, команда упала → остаётся в
очереди и код выхода 1. `-n` печатает строки команд, `--all` игнорирует очередь и
гоняет всё. Под `--root` ничего не выполняется, только печать.

Остаётся на тебе: INSTALL/REMOVE скрипты запускаются только с фазами XBPS
(`pre`/`post`, `pre-remove`/`post-remove`); конфиги — только `meow etc-update`,
никогда как побочный эффект; сервисы — `meow enable <svc>`.

**Вывод.** Данные (`list`, `search`, `info`, `log`, dry run) → stdout. Прогресс,
предупреждения, подсказки → stderr.

## Сборка

Go 1.27+. Одна зависимость: `howett.net/plist`.

```sh
git clone https://github.com/meowllluz/meowpm.git
cd meowpm
go build -o meow .
go test ./...
sudo install -Dm755 meow /usr/bin/meow
```

В работе нужны `curl`, `tar`, `zstd` (tar из Void вытаскивает `.tar.zst` через
внешний zstd), `shadow`, опционально `runit` для enable/disable.

## Конфиг

`/etc/meow/pm.conf`:

```ini
# обязательно
REPO_MAIN=https://repo-default.voidlinux.org/current
# необязательно
REPO_NONFREE=https://repo-default.voidlinux.org/current/nonfree
ARCH=x86_64
# чем драть права в подсказках: doas или sudo
ESCALATOR=doas
# не трогать никогда. На Meow Linux base-files несёт брендинг
IGNORE_PACKAGES=base-files
```

```sh
sudo meow sync
meow search nvim
sudo meow install neovim
sudo meow upgrade -n
```

`IGNORE_PACKAGES` — жёсткий блок: установка, обновление и резолв падают, если такой
пакет просят напрямую или тянут зависимостью.

## Что где лежит

```
/var/db/meow/
  installed.list        name|version|date|auto, строка на пакет
  <pkg>.json            файлы + sha256, зависимости, provides, conflicts, статус
  <pkg>.install         INSTALL-скрипт пакета, если есть
  <pkg>.remove          REMOVE-скрипт пакета, если есть
  journal.json          незакрытая транзакция (живёт только во время неё)
  hooks.pending         очередь для `meow autorun`
  log/                  логи sync/install/upgrade/repair
/var/cache/meow/
  repo_<repo>.json      кеш индекса
  repo_<repo>.plist     распакованный index.plist (для отладки)
  search_<repo>.txt     плоский индекс для `search`
  <pkg>-<ver>.<arch>.tar.zst  скачанные пакеты
```

Скрипты вызываются как `sh <script> <phase> <update>`, фаза `pre`/`post` для INSTALL и
`pre-remove`/`post-remove` для REMOVE, update — `yes`/`no`. Env: `PKGNAME`,
`VERSION`, `UPDATE`, `PKG_DESTDIR`.

## Тесты

```sh
go test ./...                                  # версии, resolve, files.plist, БД, autorun
sudo ./scripts/test-chroot.sh                  # интеграция в chroot (свежий Void rootfs)
ROOT=/tmp/void sudo ./scripts/test-chroot.sh   # то же в свой каталог
```

Интеграционный скрипт качает текущий Void glibc rootfs, поднимает в нём
`curl/tar/shadow/runit/zstd` нативным xbps, собирает meow внутри и гоняет
`sync → install → list/info/search → remove`.

## Попробовать на обычном Void

[xbps2meow](https://github.com/meowllluz/xbps2meow) переводит `/var/db/xbps` в формат
meow. После этого xbps можно снести, а meow будет обновлять те же пакеты из тех же
репозиториев. Импортированные пакеты получают `Auto=false`, поэтому `remove -R` не
считает их сиротами.

## Чего нет намеренно

Нет downgrade, hold/pinning, установки локальных `.xbps`, проверки подписи
репозитория (только sha256 пакета), автоматических триггеров как в xbps (хуки ждут
`meow autorun`), автоматического `autoremove` — это `meow remove --orphans` (или `remove -R`).

## О проекте

Проект одного человека. Большую часть Go-кода пишет ИИ-агент по текстовому описанию
того, как всё должно работать. Публикуется как есть; issue приветствуются.

*by AI agent

## Ссылки

- Форматы `.xbps`/`index.plist`: `Manual.md` в `void-packages` и
  [void-linux/xbps](https://github.com/void-linux/xbps) (`lib/package_unpack.c`).
- Сборка системы: `scripts/build-rootfs.sh`, `live/build-iso.sh`, `live/meow-install`.

GNU GPL v2 — [LICENSE](LICENSE).
