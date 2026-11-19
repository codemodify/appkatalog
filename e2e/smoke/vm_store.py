"""appkatalog-registry's part of the smoke in the desktop VM (M3, spec 9),
called by vm.py with the publisher's keys and proof file it made.

Nothing reaches the internet: a throwaway certificate authority (testca),
the publisher's files served over TLS on 127.0.0.1:50160 by a small
Python server, the store on https://127.0.0.1:50150 (its review page
also on http://127.0.0.1:50151, the tunnel's address), its proof file
given by the operator (an air-gapped store). A user of their own (a home
and a runtime folder of its own, the authority trusted by SSL_CERT_FILE)
installs from the store.

The steps: the packager publishes (the signature is the login) and the
first publish waits; a curator signs in to the review page in Chromium,
reads the item (the checks) and approves; the daemon adds the store's
registry by its root key and installs; the next version is live at once;
the curator's badge reaches the daemon; the publisher yanks a version and
the daemon no longer offers it.
"""

import http.server
import json
import ssl
import subprocess
import threading

STORE = "https://127.0.0.1:50150"
REVIEW = "http://127.0.0.1:50151"
FILES = "https://127.0.0.1:50160"
APP = "example.com/store-hello"


def packager(s, work, *args, env=None, code=0):
    environment = s._env(None, env)
    done = subprocess.run([str(s.bins / "appkatalog-packager"), *args], capture_output=True, text=True, cwd=str(work), timeout=180, env=environment)
    output = done.stdout + done.stderr
    s.note(f"$ appkatalog-packager {' '.join(args)}  (exit {done.returncode})\n{output.strip()[-800:]}")
    if code is not None and done.returncode != code:
        raise AssertionError(f"appkatalog-packager {' '.join(args)}: exit {done.returncode}: {output[-600:]}")
    return output


def release(s, work, keys, version, seq, icon_png):
    src = work / "store-hello"
    (src / "dist/linux-amd64/bin").mkdir(parents=True, exist_ok=True)
    (src / "art").mkdir(exist_ok=True)
    (src / "art/icon.png").write_bytes(icon_png())
    script = src / "dist/linux-amd64/bin/store-hello"
    script.write_text(f'#!/bin/sh\necho "store-hello {version} $*"\n')
    script.chmod(0o755)
    source = {
        "kind": "appkatalog/source", "schema": 1, "app": APP,
        "publisher": {"name": {"en": "Example"}, "url": "https://example.com"},
        "title": {"en": "Store Hello"}, "summary": {"en": "Says hello, from the store"},
        "description": {"en": "# Store Hello\n\nPublished through **appkatalog-registry**."},
        "channels": ["stable"], "platforms": ["linux/amd64"], "dist": "dist/{os}-{arch}", "format": {"*": "tar.xz"},
        "urls": [FILES + "/store-hello/out/{version}/{file}"], "media_urls": [FILES + "/store-hello/out/{version}/{file}"],
        "commands": [{"name": "store-hello", "main": True, "path": {"linux": "bin/store-hello"},
                      "menu": {"title": {"en": "Store Hello"}, "icon": "icon", "categories": ["Utility"]}}],
        "media": {"icon": "art/icon.png"}, "permissions": ["network"],
    }
    (src / "appkatalog-app.json").write_text(json.dumps(source, indent=1))
    packager(s, src, "build", "--version", version, "--seq", str(seq), ".")
    packager(s, src, "sign", "--key", str(keys / "publisher.key"), f"out/{version}")
    return src / "out" / version


def serve_files(folder, certs):
    """The publisher's files over TLS: a Python server in a thread."""
    handler = lambda *a, **k: http.server.SimpleHTTPRequestHandler(*a, directory=str(folder), **k)
    server = http.server.ThreadingHTTPServer(("127.0.0.1", 50160), handler)
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    context.load_cert_chain(str(certs / "cert.pem"), str(certs / "key.pem"))
    server.socket = context.wrap_socket(server.socket, server_side=True)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    return server


def smoke_store(s, work, keys, icon_png, run, offline):
    certs = work / "certs"
    store_dir = work / "store"
    token = "smoke-curator-token-0123456789"
    trusted = {"SSL_CERT_FILE": str(certs / "ca.pem")}
    user = s.home("store-user", runtime=True)
    env = dict(offline, **trusted)
    page = None
    server = None
    public = {}

    with s.step("store: a test CA, the publisher's files over TLS, a store registry, appkatalog-registry starts", critical=True, timeout=180):
        subprocess.run([str(s.bins / "testca"), str(certs)], check=True, timeout=60)
        server = serve_files(work, certs)
        for name in ("store-root", "store-index", "store-approval"):
            public[name] = packager(s, work, "key", "new", "--out", str(keys / f"{name}.key")).splitlines()[0].strip()
        packager(s, work, "registry", "init", str(store_dir / "registry"), "--id", "store.test", "--url", STORE + "/registry/", "--name", "Test store")
        packager(s, work, "registry", "keyring", str(store_dir / "registry"), "--root", str(keys / "store-root.key"),
                 "--index", public["store-index"], "--approval", public["store-approval"])
        digest = subprocess.run(["python3", "-c", f"import hashlib;print(hashlib.sha256({token!r}.encode()).hexdigest())"],
                                capture_output=True, text=True, check=True).stdout.strip()
        config = {"listen": "127.0.0.1:50150", "review_listen": "127.0.0.1:50151", "folder": str(store_dir / "registry"),
                  "state": str(store_dir / "state"), "index_key": str(keys / "store-index.key"), "approval_key": str(keys / "store-approval.key"),
                  "curators": {"ana": digest}, "proofs": {"example.com": str(keys / "proof.json")},
                  "tls": {"cert": str(certs / "cert.pem"), "key": str(certs / "key.pem")}}
        (store_dir / "store.json").write_text(json.dumps(config, indent=1))
        s.program("store", "appkatalog-registry", ["--config", str(store_dir / "store.json")], env=env)
        s.wait_port(50150)
        s.wait_port(50151)

    upload = ""
    with s.step("store: the packager publishes; a new publisher's first publish waits for a curator", critical=True, timeout=180):
        out = release(s, work, keys, "1.0", 1, icon_png)
        published = packager(s, work, "publish", str(out), "--store", STORE, "--key", str(keys / "publisher.key"), env=trusted)
        s.check(": waiting" in published and "FAIL" not in published, "waiting, every check passed", published)
        upload = published.split()[1].rstrip(":")
        status = packager(s, work, "store", "status", upload, "--store", STORE, "--key", str(keys / "publisher.key"), env=trusted)
        s.check("waiting" in status, "the state asked by the publisher", status)

    with s.step("store: a curator signs in to the review page, reads the item and approves", critical=True, timeout=120):
        page = s.browser().open(REVIEW + "/review", width=1366, height=768, name="review")
        page.eval(f"document.querySelector('input[name=token]').value = {json.dumps(token)}")
        page.click("#sign-in")
        page.wait("the queue", f"document.body.innerText.includes('Waiting') && document.body.innerText.includes({json.dumps(APP + ' 1.0')})", timeout=15)
        page.shot("queue")
        page.click(f"a[href='/review/uploads/{upload}']")
        page.wait("the item", "!!document.getElementById('approve')", timeout=15)
        body = page.eval("document.body.innerText")
        for words in ("archive linux/amd64", "file store-hello-1.0-linux-amd64.tar.xz", "passed", "The app's first version here."):
            s.check(words in body, f"the item says {words!r}", body[:1500])
        page.shot("item")
        page.click("#approve")
        page.wait("live", "document.getElementById('state')?.textContent === 'live'", timeout=30)
        page.check_errors("the review page")
        status = packager(s, work, "store", "status", upload, "--store", STORE, "--key", str(keys / "publisher.key"), env=trusted)
        s.check(": live" in status, "live", status)

    with s.step("store: a daemon adds the store's registry by its root key and installs from it", critical=True, timeout=120):
        s.program("store-daemon", "appkatalogd", home=user, env=env)
        s.wait_file(user.runtime / "appkatalog" / "appkatalogd.sock")
        run_env = dict(env, XDG_RUNTIME_DIR=str(user.runtime))
        run(s, user, ["appkatalog", "registry", "add", STORE + "/registry/", "--key", public["store-root"]], env=run_env)
        run(s, user, ["appkatalog", "install", APP], env=run_env)
        output = run(s, user, ["store-hello"], env=run_env)
        s.check(output.strip() == "store-hello 1.0", "the shim runs what the store published", output)

    with s.step("store: the next version is live at once; the curator's badge and the publisher's yank reach the daemon", timeout=240):
        out = release(s, work, keys, "2.0", 2, icon_png)
        published = packager(s, work, "publish", str(out), "--store", STORE, "--key", str(keys / "publisher.key"), env=trusted)
        s.check(": live" in published, "a known publisher's version: live at once", published)
        run_env = dict(env, XDG_RUNTIME_DIR=str(user.runtime))
        run(s, user, ["appkatalog", "registry", "refresh"], env=run_env)
        listed = json.loads(run(s, user, ["appkatalog", "list", "--json"], env=run_env))
        row = next(a for a in listed["apps"] if a["id"] == APP)
        s.check(row.get("latest") == "2.0" and row.get("update"), "2.0 offered", json.dumps(row))
        page.send("Page.navigate", {"url": REVIEW + "/review/registry"})
        page.wait("the takedowns page", "document.readyState === 'complete' && document.body.innerText.includes('Takedowns and badges')", timeout=15)
        page.shot("registry")
        page.click(f"form input[name=version][value='2.0'] ~ button[value=badge]")
        page.wait("done", "document.readyState === 'complete' && document.body.innerText.includes('Done.')", timeout=20)
        run(s, user, ["appkatalog", "registry", "refresh"], env=run_env)
        listed = json.loads(run(s, user, ["appkatalog", "list", "--json"], env=run_env))
        row = next(a for a in listed["apps"] if a["id"] == APP)
        s.check(row.get("approved") is True, "the badge (approved) at the daemon", json.dumps(row))
        packager(s, work, "store", "yank", APP + "@2.0", "--reason", "Crashes on start", "--store", STORE, "--key", str(keys / "publisher.key"), env=trusted)
        run(s, user, ["appkatalog", "registry", "refresh"], env=run_env)
        listed = json.loads(run(s, user, ["appkatalog", "list", "--json"], env=run_env))
        row = next(a for a in listed["apps"] if a["id"] == APP)
        s.check(row.get("latest") == "1.0" and not row.get("update"), "2.0 yanked: no longer offered", json.dumps(row))
        page.send("Page.navigate", {"url": REVIEW + "/review/log"})
        page.wait("the log", "document.readyState === 'complete' && document.body.innerText.includes('yanked (by its publisher)')", timeout=15)
        s.check("approved (badge)" in page.eval("document.body.innerText"), "the log names the curator's badge")
        page.shot("log")

    # the publisher's files stay served: the fleet's steps install from the store
    return public.get("store-root", "")

