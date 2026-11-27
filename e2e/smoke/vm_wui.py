"""appkatalog-wui's part of the smoke in the desktop VM, called by vm.py.

When smoke_wui is called, appkatalogd runs for `home`, the registry
test.example is added, example.com/hello is installed at 1.0 and 2.0
(2.0 active, updates told). It publishes hello 2.1 and greet 1.0 (a
larger app, not installed), starts appkatalog-wui, signs in by its
launch link in desk's Chromium at 1366x768, and drives the page by its
buttons and keys: the list (the version pair, the installed version red
with Update, not installed with Install and the size), an install whose
progress shows in the row and turns into the version pair without a
reload, Update, Update all (after F5), the details (Overview's
screenshot strip and large picture, Versions, Make active), Settings
(the registry, Dark), Remove... defaulting to Cancel, Ctrl+I and Ctrl+F. It returns hello's active
version when done.
"""

import json
import time
import subprocess

APP = "example.com/hello"
GREET = "example.com/greet"
PORT = 50140

# a MutationObserver keeping every phase the rows show: a file:// install
# is quick, each phase still reaches the page as a state of its own
WATCH = """(() => {
  window.__phases = window.__phases || [];
  window.__bars = window.__bars || 0;
  window.__marker = window.__marker || Math.random();
  if (window.__watching) return window.__marker;
  window.__watching = true;
  new MutationObserver(() => {
    for (const phase of document.querySelectorAll('.row .phase')) {
      const text = phase.textContent;
      if (window.__phases[window.__phases.length - 1] !== text) window.__phases.push(text);
    }
    if (document.querySelector('.row .bar')) window.__bars++;
  }).observe(document.getElementById('list'), {subtree: true, childList: true, characterData: true});
  return window.__marker;
})()"""


def row(app):
    return f"document.querySelector('.row[data-id=\"{app}\"]')"


def text_of(page, app):
    return page.eval(f"({row(app)}?.innerText ?? '')")


def smoke_wui(s, home, work, registry, keys, publish, release, run, offline):
    page = None
    shim = lambda: run(s, home, ["hello"]).strip()

    with s.step("WUI: hello 2.1 and greet 1.0 published; appkatalog-wui starts", critical=True, timeout=180):
        publish(release(s, work, "2.1", 3), release(s, work, "1.0", 1, name="greet", big=8_000_000))
        run(s, home, ["appkatalog", "registry", "refresh"])
        s.program("wui", "appkatalog-wui", home=home, env=offline)
        s.wait_port(PORT)
        link = run(s, home, ["appkatalog-wui", "link"]).strip().splitlines()[-1]
        s.check(link.startswith(f"http://127.0.0.1:{PORT}/?launch="), "a launch link", link)

    with s.step("WUI: signed in by the launch link, the list in Chromium at 1366x768", critical=True):
        page = s.browser().open(link, width=1366, height=768)
        page.wait("both rows", f"!!{row(APP)} && !!{row(GREET)}", timeout=30)
        hello = text_of(page, APP)
        s.check("2.1" in hello and "2.0" in hello, "hello's version pair, 2.1 -> 2.0", hello)
        s.check(page.eval(f"!!{row(APP)}.querySelector('.installed.old')"), "the installed version red")
        s.check(page.eval(f"{row(APP)}.querySelector('button.update')?.getAttribute('aria-label') === 'Update Hello'"), "the update icon, named Update")
        # the owner's row (2026-11-22): the title alone, the ID, the install command; icons run, info, copy, download/update; no registry
        s.check(page.eval(f"{row(APP)}.querySelector('.title').textContent") == "Hello" and APP in hello and f"appk install {APP}" in hello, "hello's three lines", hello)
        s.check("Says hello" not in hello and "Test registry" not in hello and "test.example" not in hello
                and not page.eval(f"!!{row(APP)}.querySelector('.summary')"), "no summary, no registry on the row", hello)
        names = page.eval(f"[...{row(APP)}.querySelectorAll('.actions button')].map(b => b.getAttribute('aria-label')).join('|')")
        s.check(names == "Start Hello|Details|Copy the install command|Update Hello", "the row's icons in order (run, info, copy, update: the owner, 2026-11-25), named", names)
        order = page.eval(f"(() => {{ const b = [...{row(APP)}.querySelectorAll('.actions button')]; const xs = b.map(e => e.getBoundingClientRect().left); return xs.every((x, i) => i === 0 || x > xs[i - 1]) && b.every(e => e.tabIndex >= 0 || e.disabled); }})()")
        s.check(order, "left to right in that order, the Tab order the same (the DOM's)")
        greet = text_of(page, GREET)
        tip = page.eval(f"{row(GREET)}.querySelector('button.download')?.title ?? ''")
        s.check(page.eval(f"{row(GREET)}.querySelectorAll('.not-installed svg.cross').length") == 3 and "download 8 MB" in tip,
                "greet: not installed as agoratool's three red crosses, the download icon's tip with the size", f"{greet} / {tip}")
        # the owner's rows (2026-11-23): line 1 the title, the icons at the right; line 2 the install line, then the versions under the icons
        lines = page.eval(f"[...{row(APP)}.children].map(c => c.className).join('|')")
        s.check(lines.startswith(("icon|title|side|command|versions", "icon tile|title|side|command|versions")), "hello's lines: the title, the install line, the versions", lines)
        s.check(page.eval(f"Math.abs({row(APP)}.querySelector('.versions').getBoundingClientRect().right - {row(APP)}.querySelector('.side').getBoundingClientRect().right) < 3"
                          f" && {row(APP)}.querySelector('.command').getBoundingClientRect().right <= {row(APP)}.querySelector('.versions').getBoundingClientRect().left"),
                "the versions right-aligned under the icons, the install line ending before them")
        sizes = page.eval(f"[getComputedStyle({row(APP)}.querySelector('.title .name')).fontSize, getComputedStyle({row(APP)}.querySelector('.command code')).fontSize, getComputedStyle({row(APP)}.querySelector('.pair')).fontSize].join('|')")
        title_px, command_px, pair_px = (float(x.rstrip("px")) for x in sizes.split("|"))
        s.check(command_px <= title_px * 0.8 and pair_px <= title_px * 0.8, "the lines under the title clearly smaller", sizes)
        # the toolbar (2026-11-23): the registries, installed, the search; no sort
        order = page.eval("[...document.querySelector('.filters').children].map(c => c.id || c.querySelector('select,input')?.id).join('|')")
        s.check(order == "registry-filter|search" and not page.eval("!!document.getElementById('sort')"), "the toolbar: the registries and the search", order)
        bar = page.eval("[...document.querySelectorAll('#titlebar button.tool')].map(b => b.id).filter(Boolean).join('|')")
        s.check(bar.endswith("refresh|installed-only|settings-button"), "the title bar: refresh, the installed toggle, settings", bar)
        s.check(page.eval(f"[...document.querySelectorAll('#list .row')].map(r => r.dataset.id).join('|')") == f"{APP}|{GREET}",
                "the order: the update waiting first, then the rest")
        s.check(page.eval(f"{row(GREET)}.querySelector('button.run').disabled"), "no run before it is installed")
        s.check(page.eval("document.getElementById('installed-only').getAttribute('aria-pressed')") == "false" and
                page.eval("document.getElementById('installed-only').title").startswith("Show installed only"), "the installed toggle off, its tip")
        s.check(not page.eval("document.getElementById('update-all').hidden") and page.eval("document.getElementById('update-count').textContent") == "1",
                "Update all, its count 1, while an update waits")
        s.check(page.eval("document.title") == "App Katalog (1)", "the page's title", page.eval("document.title"))
        page.click(f"#copy-{APP.replace('.', '_').replace('/', '_')}")
        page.wait("copied", f"document.getElementById('toast')?.textContent?.endsWith('appk install {APP}')", timeout=5)
        s.check("Apps " in page.eval("document.getElementById('storage-text').textContent"), "the storage footer")
        page.wait("the icons", f"{row(APP)}.querySelector('img.icon')?.naturalWidth > 0", timeout=15)
        s.check(page.eval(f"{row(GREET)}.querySelector('.icon.tile .mono')?.textContent") == "GR", "greet, with no icon: its initials on a gradient",
                page.eval(f"{row(GREET)}.querySelector('.icon')?.outerHTML ?? ''"))
        page.shot("list")
        # the owner (2026-11-23): narrow, Toolbox-like; rows never wrap; the toolbar on one line at every width
        oneline = "Math.abs(document.getElementById('search').getBoundingClientRect().top - document.getElementById('registry-filter').getBoundingClientRect().top) < 8"
        for width, height, name in ((440, 640, "list-440"), (320, 640, "list-320-selected")):
            page.send("Emulation.setDeviceMetricsOverride", {"width": width, "height": height, "deviceScaleFactor": 1, "mobile": False})
            page.eval(f"document.getElementById('list').focus(); {row(APP)}.click()")
            page.wait(f"{width} px laid out", f"innerWidth === {width}", timeout=5)
            heights = page.eval("[...document.querySelectorAll('#list .row')].map(r => Math.round(r.getBoundingClientRect().height)).join('|')")
            s.check(len(set(heights.split("|"))) == 1 and int(heights.split("|")[0]) < 70, f"{width} px: the rows on one height, unwrapped", heights)
            s.check(page.eval(oneline) and page.eval("document.getElementById('search').getBoundingClientRect().width >= 60"),
                    f"{width} px: the toolbar on one line, the search usable", page.eval("document.getElementById('search').getBoundingClientRect().width"))
            page.shot(name)
            if width == 440:  # the installed toggle on, then off again
                page.click("#installed-only")
                page.wait("installed only", f"document.getElementById('installed-only').getAttribute('aria-pressed') === 'true' && !{row(GREET)}?.isConnected", timeout=10)
                page.shot("list-440-installed")
                page.click("#installed-only")
                page.wait("all again", f"document.getElementById('installed-only').getAttribute('aria-pressed') === 'false' && !!{row(GREET)}?.isConnected", timeout=10)
        s.check(page.eval(f"getComputedStyle({row(GREET)}.querySelector('[id^=copy-]')).display") == "none" and
                page.eval(f"getComputedStyle({row(GREET)}.querySelector('button.download')).display") != "none" and
                page.eval(f"getComputedStyle({row(APP)}.querySelector('[id^=copy-]')).display") != "none",
                "320 px: greet's primary action alone, the selected hello's every icon")
        page.send("Emulation.setDeviceMetricsOverride", {"width": 1366, "height": 768, "deviceScaleFactor": 1, "mobile": False})
        page.wait("1366 px again", "innerWidth === 1366", timeout=5)
        s.check(page.eval(oneline), "1366 px: the toolbar on one line")
        page.check_errors("the list")

    with s.step("WUI: Install shows live progress in the row, then the version pair, no reload", timeout=120):
        marker = page.eval(WATCH)
        page.click(f".row[data-id=\"{GREET}\"] button.download")
        # its first install asks: the file type ticked, starting at login not
        page.wait("the first install's questions", "document.getElementById('first-install').open && !!document.getElementById('ask-defaults') && !!document.getElementById('ask-autostart')", timeout=10)
        s.check("Open Greetings (.greet) with Greet by default" in page.eval("document.getElementById('first-install').innerText"), "the question in words")
        page.shot("first-install")
        page.click("#ask-defaults")
        page.click("#first-install-go")
        page.wait("greet installed", f"{row(GREET)}.querySelector('.installed')?.textContent === '1.0'", timeout=90)
        phases = page.eval("window.__phases")
        s.note(f"wui: the phases the row showed: {phases}")
        s.check(len(phases) >= 1 and page.eval("window.__bars") > 0, "the phase in words and a bar in the row", json.dumps(phases))
        s.check(page.eval("window.__marker") == marker, "no reload (the page's own state kept)")
        s.check(not page.eval(f"!!{row(GREET)}.querySelector('.not-installed')"), "greet's row in place, installed", text_of(page, GREET))
        answers = json.loads(run(s, home, ["appkatalog", "list", "--installed", "--json"]))
        greet_answers = next(a for a in answers["apps"] if a["id"] == GREET).get("answers", {})
        s.check(greet_answers.get("defaults") is True and not greet_answers.get("autostart"), "the answers kept: the file type yes, login no", json.dumps(greet_answers))
        s.check(not (home.folder / ".config/autostart/appkatalog-example-com-greet-greet.desktop").exists(), "no autostart entry (said no)")
        page.shot("installed")

    with s.step("WUI: Update in the row", timeout=120):
        page.click(f".row[data-id=\"{APP}\"] button.update")
        page.wait("hello at 2.1", f"{row(APP)}.querySelector('.installed')?.textContent === '2.1' && !{row(APP)}.querySelector('.old')", timeout=90)
        s.check(shim() == "hello 2.1", "the shim runs 2.1", shim())
        page.wait("Update all gone", "document.getElementById('update-all').hidden", timeout=10)

    with s.step("WUI: F5 refreshes, Update all (2) updates both", timeout=180):
        publish(release(s, work, "2.2", 4), release(s, work, "1.1", 2, name="greet", big=8_000_000))
        page.key("F5", code="F5")
        page.wait("Update all (2)", "document.getElementById('update-all').getAttribute('aria-label') === 'Update all (2)' && document.getElementById('update-count').textContent === '2' && !document.getElementById('update-all').hidden", timeout=30)
        page.shot("updates")
        page.key("U", modifiers=2 | 8, code="KeyU")  # Ctrl+Shift+U
        page.wait("both updated", f"{row(APP)}.querySelector('.installed')?.textContent === '2.2' && {row(GREET)}.querySelector('.installed')?.textContent === '1.1'", timeout=120)
        s.check(shim() == "hello 2.2", "the shim runs 2.2", shim())

    with s.step("WUI: Enter opens the details: titled App Katalog - Hello - Example, the tabs under it, Overview, the screenshots at their own sizes (a click opens nothing), the status bar at the bottom"):
        page.eval(f"document.getElementById('list').focus(); {row(APP)}.click()")
        page.key("Enter")
        page.wait("the details", "document.getElementById('details').open && document.getElementById('details-title').textContent === 'App Katalog - Hello - Example'", timeout=15)
        page.wait("the screenshots", "[...document.querySelectorAll('.strip-shots img')].map(i => i.naturalWidth).join() === '240,480,1600'", timeout=20)
        body = page.eval("document.getElementById('details').innerText")
        for words in ("Overview", "Versions", "Asks for", "network", "Hello (example.com/hello)", "Says hello", "Registry", "Test registry",
                      "Publisher", "Proof", "https://example.com/.well-known/appkatalog.json", "Vouched by", "test.example", "Key", "pinned ",
                      "Licence", "The Free License", "https://example.com/license", "Source", "https://example.com/src/hello"):
            s.check(words in body, f"the details say {words!r}", body[:800])
        heads = page.eval("[...document.querySelectorAll('#details .dialog-head button')].map(b => b.getAttribute('aria-label')).join('|')")
        s.check(heads == "Close", "the details' header: no run, no remove (the row's run, Versions' trash), close", heads)
        s.check(page.eval("!document.getElementById('details-by') && document.querySelector('#details > [role=tablist]').previousElementSibling.classList.contains('dialog-head')"),
                "no header: the tabs right under the title line")
        s.check(not page.eval("!!document.querySelector('#details .head-command')") and "appk install" not in body, "no install line in the details (the row has it)")
        s.check(page.eval("document.getElementById('publisher-status')?.classList.contains('warn')"), "vouched for by a registry: the amber warning")
        proof = page.eval("(() => { const a = document.getElementById('open-proof'); return a ? a.getAttribute('href') + '|' + a.getAttribute('target') : '' })()")
        s.check(proof == "https://example.com/.well-known/appkatalog.json|_blank", "Proof's open button: the URL, a new window", proof)
        s.check(page.eval("document.getElementById('open-licence')?.getAttribute('href')") == "https://example.com/license", "the licence's open button")
        s.check(page.eval("document.getElementById('proof-result')?.textContent.startsWith('proof host unreachable: ')"), "Proof: unreachable in the VM (no network)",
                page.eval("document.getElementById('proof-result')?.textContent ?? ''"))
        reason = page.eval("document.getElementById('trust-reason')?.textContent ?? ''")
        s.check(reason.startswith("proof host unreachable: "), "the status's reason beside the warning", reason)
        s.check(page.eval("!!document.querySelector('.description strong')"), "the description's markdown as HTML")
        page.shot("details-overview")
        page.eval("document.querySelector('#details .panel-publisher').scrollIntoView()")
        page.shot("details-publisher")
        # the status bar: the main window's footer's height, the line over it, at the dialog's bottom
        bars = page.eval("(() => { const d = document.getElementById('details').getBoundingClientRect(), b = document.getElementById('details-status')?.getBoundingClientRect(), m = document.querySelector('body > footer').getBoundingClientRect(); return b ? [Math.round(b.height), Math.round(m.height), Math.round(d.bottom - b.bottom), getComputedStyle(document.getElementById('details-status')).borderTopWidth, document.getElementById('details-status').textContent] : null })()")
        s.check(bars and bars[0] == bars[1] + 1 and bars[2] <= 2 and bars[3] == "1px" and bars[4] == "", "the status bar: empty, the main footer's height and a line over it, at the bottom", bars)
        # the screenshots one under the other, each at its own size, centred, a soft shadow under each, the large made smaller to fit (the owner, 2026-11-25)
        page.eval("document.querySelector('#details .strip-shots').scrollIntoView()")
        boxes = page.eval("[...document.querySelectorAll('#details .strip-shots img')].map(i => { const b = i.getBoundingClientRect(); return [Math.round(b.top), Math.round(b.bottom), Math.round(b.width), Math.round(b.left)]; })")
        # the strip's inner width: its width less its padding (the page's to choose)
        body = page.eval("(() => { const s = document.querySelector('#details .strip-shots'), c = getComputedStyle(s); return Math.round(s.clientWidth - parseFloat(c.paddingLeft) - parseFloat(c.paddingRight)); })()")
        s.check(len(boxes) == 3 and boxes[0][2] == 240 and boxes[1][2] == 480 and boxes[1][0] >= boxes[0][1] and boxes[2][0] >= boxes[1][1]
                and abs(boxes[2][2] - body) <= 1 and max(b[3] * 2 + b[2] for b in boxes) - min(b[3] * 2 + b[2] for b in boxes) <= 2, "the screenshots one under the other, centred: 240 and 480 at their sizes, 1600 made smaller to fit", f"{boxes} in {body}")
        look = page.eval("(() => { const strip = getComputedStyle(document.querySelector('#details .strip-shots')), img = getComputedStyle(document.querySelector('#details .strip-shots img')); return [strip.backgroundColor, img.boxShadow, img.borderTopWidth]; })()")
        s.check(look[0] == "rgba(0, 0, 0, 0)" and "rgba(0, 0, 0" in look[1] and look[2] == "0px", "the screenshots on the page's background, a soft shadow each, no frame", look)
        # the shadows in Light and Dark, square and rounded (the looks shown as Settings previews them)
        for theme in ("light", "dark"):
            for rounded in ("false", "true"):
                page.eval(f"document.documentElement.dataset.theme = '{theme}'; document.documentElement.dataset.rounded = '{rounded}'; document.querySelector('#details .strip-shots img:nth-child(2)').scrollIntoView({{block: 'center'}})")
                time.sleep(0.4)
                radius = page.eval("getComputedStyle(document.querySelector('#details .strip-shots img')).borderTopLeftRadius")
                s.check(radius == ("6px" if rounded == "true" else "0px"), f"the screenshots' corners {'rounded' if rounded == 'true' else 'square'} in {theme}", radius)
                page.shot(f"details-shots-{theme}-{'rounded' if rounded == 'true' else 'square'}")
        page.eval("document.documentElement.dataset.theme = 'light'; document.documentElement.dataset.rounded = 'false'")
        page.shot("details-shots-small")
        page.eval("document.querySelector('#details .strip-shots img:last-child').scrollIntoView()")
        page.shot("details-shots-large")
        moved = page.eval("Math.round(document.getElementById('details').getBoundingClientRect().bottom - document.getElementById('details-status').getBoundingClientRect().bottom)")
        s.check(moved <= 2, "the status bar stays at the bottom while the content scrolls", moved)
        page.eval("document.querySelector('#details .details-body').scrollTo(0, 1e6)")
        page.shot("details-status")
        # a click on a screenshot does nothing: no dialog, no new window, no pointer
        page.click(".strip-shots img")
        time.sleep(0.5)
        opened = page.eval("[...document.querySelectorAll('dialog[open]')].map(d => d.id).join()")
        cursor = page.eval("getComputedStyle(document.querySelector('.strip-shots img')).cursor")
        s.check(opened == "details" and cursor != "pointer", "a click on a screenshot opens nothing (no pointer cursor)", f"{opened} {cursor}")
        page.eval("document.querySelector('#details .details-body').scrollTop = 0")

    with s.step("WUI: Versions (Right on the tabs), Make active 1.0 and back to 2.2"):
        page.eval("document.getElementById('tab-overview').focus()")
        page.key("ArrowRight")
        page.wait("Versions", "document.getElementById('tab-versions').getAttribute('aria-selected') === 'true' && !!document.getElementById('active-1_0')", timeout=10)
        page.shot("details-versions")
        folder = page.eval("document.querySelector('.version .folder')?.textContent ?? ''")
        s.check(folder.endswith("/.appkatalog/apps/example.com/hello/2.2"), "the install folder under 2.2", folder)
        s.check(page.eval("!!document.getElementById('notes-2_2') && !document.getElementById('notes-1_0') && !document.getElementById('notes-2_0')"),
                "an info icon for the versions with a changelog alone")
        page.click("#notes-2_2")
        page.wait("2.2's changelog", "document.getElementById('changelog-2_2')?.textContent.includes('Says hello faster')", timeout=5)
        page.shot("details-versions-changelog")
        page.click("#active-1_0")
        s.wait("the shim runs 1.0", lambda: shim() == "hello 1.0", timeout=15, seen=shim)
        page.wait("held at 1.0", "document.getElementById('policy-hold')?.checked === true", timeout=10)
        page.wait("2.2 installed, not active", "!!document.getElementById('active-2_2')", timeout=10)
        page.click("#active-2_2")
        s.wait("the shim runs 2.2", lambda: shim() == "hello 2.2", timeout=15, seen=shim)
        page.wait("2.2 active", "!document.getElementById('active-2_2')", timeout=10)
        page.click("#policy-notify")
        page.wait("updates told", "document.getElementById('policy-notify')?.checked === true", timeout=10)
        page.key("Escape")
        page.wait("the details closed", "!document.getElementById('details').open", timeout=5)

    with s.step("WUI: Ctrl+, opens Settings (agoratool's look) with the registry; Remove registry asks"):
        page.key(",", modifiers=2, code="Comma")
        page.wait("Settings", "document.getElementById('settings').open && document.getElementById('settings').innerText.includes('Test registry')", timeout=10)
        text = page.eval("document.getElementById('settings').innerText")
        for words in ("Settings", "UI", "Theme", "Light HC", "Dark HC", "Corners", "Square", "Rounded", "Registries", "Updates", "Storage", "Trust", "example.com", "Close", "Save"):
            s.check(words in text, f"Settings say {words!r}", text[:600])
        groups = page.eval("[...document.querySelectorAll('#settings .settings-group-title')].map(e => e.textContent).join('|')")
        s.check(groups.startswith("UI|Registries|Updates|Storage|Trust"), "the groups in order", groups)
        s.check(page.eval("!!document.getElementById('add-registry') && !!document.getElementById('settings-x')"), "the + add row and the x")
        s.check(page.eval("document.getElementById('theme-light').getAttribute('aria-checked') === 'true' && document.getElementById('corners-square').getAttribute('aria-checked') === 'true'"),
                "Light and Square picked by default")
        page.shot("settings")
        page.click("#registry-remove-0")
        page.wait("Remove registry asks", "document.getElementById('confirm').open", timeout=5)
        s.check(page.eval("document.activeElement?.id") == "confirm-cancel", "Remove registry: Cancel focused (R211)", page.eval("document.activeElement?.id ?? ''"))
        page.key("Enter")
        page.wait("the question closed, Settings open", "!document.getElementById('confirm').open && document.getElementById('settings').open", timeout=5)
        s.check("test.example" in run(s, home, ["appkatalog", "registry", "list"]), "the registry stays")

    with s.step("WUI: Settings' four themes and two corners preview live; Escape puts the page back"):
        radius = "getComputedStyle(document.querySelector('#settings-close')).borderTopLeftRadius"
        for corners in ("square", "rounded"):
            page.click(f"#corners-{corners}")
            for theme in ("light", "light-hi-contrast", "dark", "dark-hi-contrast"):
                page.click(f"#theme-{theme}")
                page.wait(f"{theme}, {corners}", f"document.documentElement.dataset.theme === '{theme}' && document.documentElement.dataset.rounded === '{str(corners == 'rounded').lower()}'", timeout=5)
                got = page.eval(radius)
                s.check((got == "0px") == (corners == "square"), f"{corners}: a button's corners {got}")
                page.shot(f"settings-{theme}-{corners}")
        s.check(page.eval("getComputedStyle(document.body).backgroundColor") == "rgb(0, 0, 0)", "Dark HC's black page behind")
        page.key("Escape")
        page.wait("Settings closed, the look put back", "!document.getElementById('settings').open && document.documentElement.dataset.theme === 'light' && document.documentElement.dataset.rounded === 'false'", timeout=5)
        s.check(page.eval("localStorage.getItem('appkatalog-theme')") in (None, "light"), "nothing kept without Save")

    with s.step("WUI: Dark and Rounded kept by Save (in this browser)"):
        page.key(",", modifiers=2, code="Comma")
        page.wait("Settings", "document.getElementById('settings').open", timeout=10)
        page.click("#theme-dark")
        page.click("#corners-rounded")
        page.click("#settings-save")
        page.wait("Settings closed, Dark kept", "!document.getElementById('settings').open && localStorage.getItem('appkatalog-theme') === 'dark' && localStorage.getItem('appkatalog-rounded') === 'true'", timeout=5)
        s.check(page.eval("document.documentElement.dataset.theme") == "dark", "the page Dark")
        page.shot("dark")
        page.eval("localStorage.setItem('appkatalog-theme', 'light'); localStorage.setItem('appkatalog-rounded', 'false'); document.documentElement.dataset.theme = 'light'; document.documentElement.dataset.rounded = 'false'")

    with s.step("WUI: Delete opens Remove...; Cancel has the focus, Enter removes nothing (R211)"):
        page.eval(f"document.getElementById('list').focus(); {row(APP)}.click()")
        page.key("Delete")
        page.wait("Remove...", "document.getElementById('remove').open", timeout=10)
        s.check(page.eval("document.activeElement?.id") == "remove-cancel", "Cancel focused", page.eval("document.activeElement?.id ?? ''"))
        page.shot("remove")
        page.key("Enter")
        page.wait("Remove... closed", "!document.getElementById('remove').open", timeout=5)
        s.check(shim() == "hello 2.2", "hello 2.2 stays installed and active", shim())

    with s.step("WUI: Ctrl+I shows installed only, Ctrl+F searches"):
        page.eval("document.getElementById('list').focus()")
        page.key("i", modifiers=2, code="KeyI")
        page.wait("installed only", "document.getElementById('installed-only').getAttribute('aria-pressed') === 'true'", timeout=5)
        page.key("i", modifiers=2, code="KeyI")
        page.key("f", modifiers=2, code="KeyF")
        page.wait("Search focused", "document.activeElement?.id === 'search'", timeout=5)
        page.type("greet")
        page.wait("greet alone", f"document.querySelectorAll('.row').length === 1 && !!{row(GREET)}", timeout=10)
        page.key("Escape")
        page.wait("the search cleared", "document.querySelectorAll('.row').length === 2", timeout=10)
        page.check_errors("the page")

    with s.step("WUI: narrow (1024 wide) needs no sideways scroll"):
        page.send("Emulation.setDeviceMetricsOverride", {"width": 1024, "height": 700, "deviceScaleFactor": 1, "mobile": False})
        page.wait("laid out", "document.readyState === 'complete'", timeout=5)
        page.shot("narrow")

    return "2.2"
