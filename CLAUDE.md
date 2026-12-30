# OpenLog

A ham radio contest logger in Go, inspired by DXLog.net, whose `.dxn`/`.dxl`
log files it can open. Contest rules are OpenLog's own YAML (`contests/`),
the band plan and cluster list are built in, and the country files
(country-files.com) and MASTER.SCP (supercheckpartial.com) are downloaded
(`internal/refdata`). Licence: GPL-3.0-or-later (`LICENSE`); contest
definitions CC BY 4.0 (`contests/LICENSE`).

Build, test, layout, versioning and conventions:

@CONTRIBUTING.md

## Keeping the docs current

Update in the same change:

- `docs/FEATURES.md` when a user-visible feature is added or removed: one
  short line of what the operator can do, no implementation detail.
- `docs/COMMANDS.md` when a call-field command or placeholder changes (a
  test checks the commands).
- `docs/CONTEST-FORMAT.md` for a new YAML key; `docs/CONTEST-FILES.md` for
  a new engine key or built-in contest (its table is the one contest list;
  README and FEATURES only give the count and names).
- `docs/RADIOS.md` when a radio or device is tested, or what a radio family
  can do changes; mark only what was tried on the real device.
- `docs/NETWORK.md` when a message kind or sync rule changes.
- `README.md` is for operators (install and run); developer material goes
  in `CONTRIBUTING.md`.
- The project website (`../Website`, repository muumif/openlog_web)
  shows `docs/FEATURES.md` as it is and puts in sections of README.md,
  RADIOS.md, NETWORK.md, CONTEST-FORMAT.md and CONTEST-FILES.md by their
  heading
  (`<!-- include: … -->` in `Website/src/content`): renaming one of those
  headings breaks the site's build, so change the include too.

## Working rules

- Bump `version.Number` in the change that warrants it (CONTRIBUTING.md,
  "Versioning"). When unsure between two levels, say which and why.
- Only tag or push when asked.
- Run desktop tests with `-race`.
