# appkatalog: handover

## What it is
A general, white-label, cross-platform app market, the rebuild of
agoratool (frozen at its commit a29d0c3) on goframework. The owner owns
appkatalog.com and appkatalog.net.

Programs (planned): appkatalogd (daemon, owns state), appkatalog (CLI),
appkatalog-gui (desktop-web; same page as the WUI), appkatalog-tui,
appkatalog-wui, appkatalog-packager, appkatalog-registry (store service),
appkatalog-fleet (company control), appkatalog-shim.

## The owner's rules
- docs/decisions.md holds every design decision (2026-11-17/18). Follow it.
- The suite rules: ../CLAUDE.md (framework first, std lib only, the loop,
  capped.sh, GOPROXY=off, commit locally only, no attribution).

## Build, test, run
Nothing to build yet (design stage). Wiring: go.work by
goframework.io/tools/app-workspace.py.

## Where it stands
- 2026-11-18: repository created (branch dev), design decided, spec in
  progress (docs/spec.md).

## Next steps
1. The spec (docs/spec.md) for the owner's review.
2. Framework gaps as ledger rows.
3. Code, after the owner approves the spec.
