"""appkatalog-tui's part of the smoke in the desktop VM, called by vm.py
(goframework's tools/pretry.py gives `s`; its docstring says what it has).

When smoke_tui(s, home, app_id) is called, appkatalogd runs for `home`,
the registry test.example is added, and app_id (example.com/hello, title
Hello, main command hello with a menu entry and screenshots) is installed
at 1.0 with 2.0 available: an update waits. The TUI runs in a real
terminal window (desktop-ui-sample-terminal, which speaks the kitty
keyboard protocol), read through AT-SPI; every step is driven by the
page's keys alone (spec 6.8), Tab and Enter for the buttons. It leaves the
app at 2.0, active, its policy Tell me.
"""

import re
import subprocess

# nothing reaches the internet: every http(s) request goes to a dead proxy
OFFLINE = {"HTTPS_PROXY": "http://127.0.0.1:9", "HTTP_PROXY": "http://127.0.0.1:9", "NO_PROXY": ""}
PHASES = re.compile(r"Waiting|Resolving|Downloading|Checking|Unpacking|Linking")


def _run(s, home, args):
    """A program as the person runs it, the shims first on PATH: its output."""
    environment = s._env(home, dict(OFFLINE))
    environment["PATH"] = f"{home.folder}/.appkatalog/bin:{environment['PATH']}"
    program = str(s.bins / args[0]) if (s.bins / args[0]).exists() else args[0]
    done = subprocess.run([program, *args[1:]], capture_output=True, text=True, env=environment,
                          cwd=str(home.folder), timeout=60)
    return (done.stdout + done.stderr).strip()


def _shim(s, home, command):
    """What the app's shim prints: "hello <version>"."""
    return _run(s, home, [f"{home.folder}/.appkatalog/bin/{command}"])


def smoke_tui(s, home, app_id):
    tui = None
    command = app_id.rsplit("/", 1)[-1]

    with s.step("TUI: opens in a terminal, the row with the update (the installed version red, the word Update)", critical=True):
        tui = s.terminal("tui", ["appkatalog-tui"], home=home, env=OFFLINE)
        s.wait("the list", lambda: app_id in tui.screen_text() and "Clear cache" in tui.screen_text(), timeout=20,
               seen=lambda: tui.screen_text()[-800:])
        # the row alone: Search (Ctrl+F) for its full ID
        tui.key("f", mods=["ctrl"])
        tui.type(app_id)
        s.wait("the update waiting: 2.0 -> 1.0, Update, Update all (1)",
               lambda: "2.0 -> 1.0" in tui.screen_text() and "Update all (1)" in tui.screen_text()
               and re.search(r"Hello +Update", tui.screen_text()) is not None and re.search(r"2\.0 -> 1\.0 +Copy", tui.screen_text()) is not None, timeout=15,
               seen=lambda: tui.screen_text()[-800:])
        s.check("[ ] installed" in tui.screen_text() and "Update all (1)" in tui.screen_text(), "installed, the update count on Update all alone", tui.screen_text()[-600:])
        s.check(re.search(r"\$ appk install " + re.escape(app_id) + r" +2\.0 -> 1\.0 +Copy", tui.screen_text()) is not None,
                "the row's second line: $ appk install <id>, the versions, Copy", tui.screen_text()[-800:])
        s.check("App Katalog" in tui.screen_text(), "the title bar says App Katalog", tui.screen_text()[:300])
        tui.shot("update")

    with s.step("TUI: Ctrl+Enter updates, the progress in the row, then the new version pair", timeout=90):
        # wtype's Ctrl can reach the terminal after its Return (a virtual
        # keyboard's race, seen in desk): the TUI then takes a plain Enter
        # and opens the details; close them and press again
        for attempt in range(3):
            # the third time the old terminals' fallback, Alt+Enter: the
            # TUI takes it when the terminal did not answer for the kitty
            # keyboard protocol in time
            tui.key("Return", mods=["ctrl"] if attempt < 2 else ["alt"])
            try:
                s.wait("the update started", lambda: "Overview" in tui.screen_text() or "2.0 -> 1.0" not in tui.screen_text(), timeout=10)
            except Exception:
                break
            if "Overview" not in tui.screen_text():
                break
            s.note(f"tui: Ctrl+Enter arrived as Enter (attempt {attempt + 1}): the details opened; closed, pressed again")
            if attempt == 2:
                raise AssertionError("neither Ctrl+Enter nor Alt+Enter updated: both arrived as Enter")
            tui.key("Escape")
            s.wait("the details closed", lambda: "Overview" not in tui.screen_text(), timeout=10)
        seen = set()

        def updated():
            text = tui.screen_text()
            seen.update(PHASES.findall(text))
            return "2.0 -> 2.0" in text

        s.wait("2.0 -> 2.0", updated, timeout=60, seen=lambda: tui.screen_text()[-800:])
        if seen:
            s.note(f"tui: phases seen while updating: {sorted(seen)}")
        else:
            s.note("tui: the update was over before a phase could be read (AT-SPI polls); the host test checks the phases")
        s.check(_shim(s, home, command).startswith(f"{command} 2.0"), "the shim runs 2.0", _shim(s, home, command))
        s.wait("Update all gone", lambda: "Update all" not in tui.screen_text(), timeout=10)
        tui.shot("updated")

    with s.step("TUI: Enter opens the details, Overview with the screenshot strip; Right shows Versions"):
        tui.key("Return")
        # the tabs, and the page loaded (its description): the App ID row
        # sits below the fold once it is (the host test reads it), so it
        # was seen only when a poll came before the details' reload
        s.wait("Overview", lambda: all(w in tui.screen_text() for w in ("Overview", "Versions", "Says hello to whoever runs it")),
               timeout=15, seen=lambda: tui.screen_text()[-1200:])
        # the strip: its pictures' frames (their captions are the frames'
        # titles, which a small terminal may have scrolled away)
        # (one under the other since 2026-11-23: a frame's caption, or its sides)
        strip = lambda: "Screen " in tui.screen_text() or tui.screen_text().count("╰───") >= 2
        # the strip comes after the facts' Open buttons (Proof, the
        # licence, the links): up to six Tabs
        tabs = 0
        for _ in range(6):  # the first screenshot: the page scrolls to the strip (a busy desk may drop a key)
            tui.key("Tab")
            tabs += 1
            try:
                s.wait("the screenshot strip", strip, timeout=8)
                break
            except Exception:
                s.note(f"tui: no strip after Tab {tabs}")
        s.wait("the screenshot strip", strip, timeout=5, seen=lambda: tui.screen_text()[-1200:])
        tui.shot("details-overview")
        for _ in range(tabs):
            tui.key("Tab", mods=["shift"])  # back on the tab strip
        versions = lambda: all(w in tui.screen_text() for w in ("Channel", "Tell me", "Make active", "(active)"))
        for attempt in range(3):  # a busy desk may drop a Tab or a Shift+Tab: the focus one off the strip
            tui.key("Right")
            try:
                s.wait("Versions", versions, timeout=5)
                break
            except Exception:
                s.note(f"tui: no Versions after Right {attempt + 1}")
                tui.key("Tab", mods=["shift"])
        s.wait("Versions", versions, timeout=5, seen=lambda: tui.screen_text()[-1200:])
        tui.shot("details-versions")

    with s.step("TUI: Make active 1.0, then 2.0 again (the shim says which runs)"):
        # from the tab strip: the channel, the source, the policy, Show all
        # channels, 2.0's Remove, then 1.0's Make active
        for _ in range(6):
            tui.key("Tab")
        tui.key("Return")
        s.wait("the shim runs 1.0", lambda: _shim(s, home, command).startswith(f"{command} 1.0"), timeout=15,
               seen=lambda: _shim(s, home, command))
        s.wait("held at 1.0", lambda: "Hold at 1.0" in tui.screen_text(), timeout=10, seen=lambda: tui.screen_text()[-1200:])
        tui.shot("made-active-1.0")
        tui.key("Escape")
        s.wait("the details closed", lambda: "Overview" not in tui.screen_text(), timeout=10)
        tui.key("Return")
        s.wait("the details again", lambda: "Overview" in tui.screen_text(), timeout=15)
        tui.key("Right")
        s.wait("Versions again", lambda: "Make active" in tui.screen_text(), timeout=10)
        # 2.0's Make active, the first version's button now
        for _ in range(5):
            tui.key("Tab")
        tui.key("Return")
        s.wait("the shim runs 2.0", lambda: _shim(s, home, command).startswith(f"{command} 2.0"), timeout=15,
               seen=lambda: _shim(s, home, command))
        tui.shot("made-active-2.0")
        tui.key("Escape")
        s.wait("the details closed", lambda: "Overview" not in tui.screen_text(), timeout=10)

    with s.step("TUI: Ctrl+, opens Settings with the registry; Escape closes it"):
        tui.key("comma", mods=["ctrl"])
        s.wait("Settings", lambda: all(w in tui.screen_text() for w in ("Language", "Registries", "Test")), timeout=10,
               seen=lambda: tui.screen_text()[-1200:])
        s.check("test.example" in tui.screen_text() or "Test" in tui.screen_text(), "the registry listed", tui.screen_text()[-1200:])
        tui.shot("settings")
        tui.key("Escape")
        s.wait("Settings closed", lambda: "Language (a code" not in tui.screen_text(), timeout=10)

    with s.step("TUI: Alt+X quits (the program ends, the daemon goes on)"):
        tui.key("Escape")  # the search cleared
        tui.key("x", mods=["alt"])
        s.wait("the TUI ended", lambda: not tui.alive() or not tui.windows(), timeout=10)
        listed = _run(s, home, ["appkatalog", "list"])
        s.check(app_id in listed, "the daemon still answers", listed)

    # as found: 2.0 active, updates told (Make active 1.0 held them)
    _run(s, home, ["appkatalog", "use", app_id, "2.0"])
    _run(s, home, ["appkatalog", "policy", app_id, "notify"])
    s.check(_shim(s, home, command).startswith(f"{command} 2.0"), "2.0 active when done", _shim(s, home, command))
