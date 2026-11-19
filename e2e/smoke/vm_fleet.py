"""appkatalog-fleet's part of the smoke in the desktop VM (M4, spec 10 and
4.7), called by vm.py after the store's steps (vm_store.py: the test CA,
the store's registry on https://127.0.0.1:50150, example.com/store-hello
published there).

The fleet on https://127.0.0.1:50170 (the test CA's certificate), its
policy signed offline with appkatalog-fleet policy sign; the machine's
system daemon (appkatalogd --system, its folder and socket of its own:
the VM's user stands in for root) enrolled with a one-time code by
appkatalog --system fleet join; the policy's registry added, its required
app installed system-wide and run through the system's shim; the fleet
lists the machine and its inventory; a user's daemon on the machine is
managed by its rules (a denied app refused); a new policy pushed and
applied.
"""

import json
import subprocess

FLEET = "https://127.0.0.1:50170"
STORE = "https://127.0.0.1:50150"
APP = "example.com/store-hello"


def smoke_fleet(s, work, keys, run, offline, store_root, registry_root):
    certs = work / "certs"
    fleet_dir = work / "fleet"
    system_root = work / "system"
    socket = s.out / "sys.sock"
    trusted = {"SSL_CERT_FILE": str(certs / "ca.pem")}
    system_env = dict(offline, **trusted, APPKATALOG_SYSTEM_SOCKET=str(socket), APPKATALOG_SYSTEM_ROOT=str(system_root))
    admin = s.home("fleet-admin", runtime=True)
    user = s.home("fleet-user", runtime=True)
    fleet_config = fleet_dir / "fleet.json"

    def fleet(*args, code=0):
        words = 2 if args[0] in ("enrol", "policy") else 1
        command = [str(s.bins / "appkatalog-fleet"), *args[:words]]
        if args[:2] != ("policy", "sign"):
            command += ["--config", str(fleet_config)]  # the flags before the operands (Go's flag package)
        command += list(args[words:])
        done = subprocess.run(command, capture_output=True, text=True, timeout=60, env=s._env(None, offline))
        output = done.stdout + done.stderr
        s.note(f"$ appkatalog-fleet {' '.join(args)}  (exit {done.returncode})\n{output.strip()[-800:]}")
        if done.returncode != code:
            raise AssertionError(f"appkatalog-fleet {' '.join(args)}: exit {done.returncode}: {output[-600:]}")
        return done.stdout

    def policy(serial, groups):
        body = {"fleet": "acme-it", "serial": serial, "issued": "2026-01-01T00:00:00Z", "expires": "2099-01-01T00:00:00Z",
                "sources": [{"id": "store.test", "url": STORE + "/registry/", "root": store_root}], "groups": groups, "report_every": "1h"}
        (fleet_dir / f"policy-{serial}.json").write_text(json.dumps(body, indent=1))
        signed = fleet("policy", "sign", "--key", str(keys / "fleet.key"), str(fleet_dir / f"policy-{serial}.json"))
        (fleet_dir / f"signed-{serial}.json").write_text(signed)
        return fleet_dir / f"signed-{serial}.json"

    with s.step("fleet: appkatalog-fleet serves with its policy signed offline; the system daemon starts", critical=True, timeout=120):
        fleet_dir.mkdir(parents=True, exist_ok=True)
        done = subprocess.run([str(s.bins / "appkatalog-packager"), "key", "new", "--out", str(keys / "fleet.key")], capture_output=True, text=True, check=True, timeout=30)
        fleet_key = done.stdout.splitlines()[0].strip()
        fleet_config.write_text(json.dumps({"listen": "127.0.0.1:50170", "state": str(fleet_dir / "state"), "key": fleet_key,
                                            "tls": {"cert": str(certs / "cert.pem"), "key": str(certs / "key.pem")}}, indent=1))
        s.program("fleet", "appkatalog-fleet", ["serve", "--config", str(fleet_config)], env=offline)
        s.wait_port(50170)
        fleet("policy", "push", str(policy(1, {"*": {"required": [{"app": APP, "scope": "system"}], "deny": {"apps": ["example.com/hello"]},
                                                     "user_installs": "allowed-only", "allow": {"publishers": [], "apps": [APP]}}})))
        s.program("system-daemon", "appkatalogd", ["--system", "--root", str(system_root), "--socket", str(socket)], home=admin, env=system_env)
        s.wait_file(socket)

    with s.step("fleet: the machine enrols with a one-time code; the required app is installed system-wide", critical=True, timeout=240):
        printed = fleet("enrol", "new", "--group", "build")
        code = printed.split()[1]
        key = printed.split("--key ")[1].split()[0]
        # offline: the publisher's key pinned by hand on the system daemon
        proof = json.loads((keys / "proof.json").read_text())
        publisher_key = f"{proof['keys'][0]['id']}:{proof['keys'][0]['public']}"
        run(s, admin, ["appkatalog", "--system", "trust", "accept", "example.com", publisher_key], env=system_env)
        joined = run(s, admin, ["appkatalog", "--system", "fleet", "join", FLEET, "--code", code, "--key", key], env=system_env)
        s.check("enrolled in acme-it" in joined and "groups build" in joined, "enrolled", joined)
        run(s, admin, ["appkatalog", "--system", "fleet", "join", FLEET, "--code", code, "--key", key], env=system_env, code=1)
        s.wait("store-hello installed system-wide", lambda: (system_root / "bin" / "store-hello").exists(), timeout=120)
        output = subprocess.run([str(system_root / "bin" / "store-hello")], capture_output=True, text=True, timeout=30).stdout
        s.check(output.startswith("store-hello 1.0"), "the system's shim runs it", output)
        listed = run(s, admin, ["appkatalog", "--system", "list", "--installed"], env=system_env)
        s.check(APP in listed, "the system daemon lists it", listed)

    with s.step("fleet: the fleet lists the machine, its inventory and the policy it applied", timeout=60):
        def reported():
            listed = json.loads(fleet("machines", "--json"))
            machines = listed.get("machines") or []
            return machines and any(a["id"] == APP for a in machines[0]["inventory"].get("apps") or []) and machines[0]["inventory"]["serial"] == 1
        s.wait("the report", reported, timeout=60, every=1)
        s.note(fleet("machines"))

    with s.step("fleet: a user's daemon on the machine follows its rules", timeout=120):
        s.program("fleet-user-daemon", "appkatalogd", home=user, env=dict(offline, APPKATALOG_SYSTEM_ROOT=str(system_root)))
        s.wait_file(user.runtime / "appkatalog" / "appkatalogd.sock")
        user_env = dict(offline, APPKATALOG_SYSTEM_ROOT=str(system_root))
        status = run(s, user, ["appkatalog", "fleet", "status"], env=user_env)
        s.check("managed by the machine's fleet acme-it" in status, "managed", status)
        registry = work / "registry"
        run(s, user, ["appkatalog", "registry", "add", f"file://{registry}/", "--key", registry_root], env=user_env)
        refused = run(s, user, ["appkatalog", "install", "example.com/hello"], env=user_env, code=4)
        s.check("denies example.com/hello" in refused, "a denied app refused", refused)

    with s.step("fleet: a new policy is pushed and applied in seconds", timeout=120):
        fleet("policy", "push", str(policy(2, {"*": {"required": [{"app": APP, "scope": "system"}], "updates": {"mode": "auto"}}})))
        s.wait("policy 2 applied", lambda: "policy 2" in run(s, admin, ["appkatalog", "--system", "fleet", "status"], env=system_env), timeout=60, every=1)
        user_status = lambda: run(s, user, ["appkatalog", "fleet", "status"], env=dict(offline, APPKATALOG_SYSTEM_ROOT=str(system_root)))
        s.wait("the users' daemons follow", lambda: "policy 2" in user_status(), timeout=30, every=1, seen=user_status)
