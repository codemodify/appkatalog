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
- 2026-11-18: repository created (branch dev), design decided.
- 2026-11-18: **docs/spec.md written for the owner's review** (sections
  1-13: programs, registry format, trust, daemon, pipeline, UIs with ASCII
  mockups, CLI, packager, store, fleet, framework use and gaps,
  milestones, 21 open questions). docs/registry-examples/ holds the
  example JSON (index, listing, a full manifest, proof files, the
  authoring file, a brand, a fleet policy) with real Ed25519 signatures
  from throwaway keys (the generator stays out of the repository; it
  re-verifies every signature). Everything the spec adds beyond
  decisions.md is marked "(filled in)".
- 2026-11-18: the owner answered the spec's questions (decisions.md,
  "Spec open questions, the owner's answers"); **spec.md revised to
  follow them**: full IDs always (no short form), appkatalog's own ID
  appkatalog.net/appkatalog, the authoring file renamed
  appkatalog-app.json (the proof file stays appkatalog.json), DNS TXT
  proofs dropped, ~/.appkatalog for every edition, the storage footer
  kept (owner-approved exception), CLI alias `appk`, the keys approved
  (Alt+X quits the TUI, no Ctrl+Q). Section 13 keeps the record; open:
  12 (GUI chrome, pending the desktop-web embedding investigation) and
  18 (code signing, later). The examples' signed content didn't change
  (only authoring/appkatalog.json renamed); every JSON file parses and
  every signature whose public key is in the files re-verifies (the
  fleet policy's key was never written down; its file is unchanged).
- Framework gaps filed: goframework app-requests.md R304-R310
  (goframework 396c61a): desktop entries, PATH/Places.Bin, a signing
  format, confined links and safe modes, desktop-web's tray menu and
  badge, the app protocol over desktop-web's bridge, hashing while
  downloading. "Version ordering" is not a gap (release sequence;
  xtend-strings NaturalCompare for min_os).

## Next steps
1. Open question 12 (GUI chrome): the desktop-web embedding
   investigation, then the owner decides; 18 (code signing) later.
2. The owner approves docs/spec.md.
3. M1 (spec section 12), after the owner approves: format, packager,
   static registry, CLI, daemon install; its pre-try gate entry
   (e2e/smoke/) with a local static registry.
