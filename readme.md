### appkatalog

- From the Greek `katalogos` - the list
- A white-label app registry + tooling to package/install/update apps
- The technology provides the mechanism
	- as a company to provide your customers an app that will let them install your products
	- as a community to provide own app store type experience to allow users install your products
- `appkatalog.net` - is a courtesy directory and sample how to do it: only the discovery index of publishers' registries, it publishes and hosts nothing; App Katalog itself is published and hosted by `codemodify.net` itself
- `App Katalog` itself is published by `codemodify.net`, like any other publisher's app
- first steps for people using it: [`guide.md`](guide.md)

### how it works - self-hosted and branded
- publish `https://example.com/appkatalog/` with registry info you get from `App Katalog Packager`
- users install `App Katalog` using install package
	- download `https://downloads.example.com/appkatalog-windows-arm64.msi`
	- download `https://downloads.example.com/appkatalog-windows-amd64.msi`

	- download `https://downloads.example.com/appkatalog-macos-arm64.pkg`
	- download `https://downloads.example.com/appkatalog-macos-amd64.pkg`

	- download `https://downloads.example.com/appkatalog-linux-arm64.pkg.tar.zst` - arch
	- download `https://downloads.example.com/appkatalog-linux-amd64.pkg.tar.zst`

	- download `https://downloads.example.com/appkatalog-linux-arm64.deb` - debian/ubuntu
	- download `https://downloads.example.com/appkatalog-linux-amd64.deb`

	- download `https://downloads.example.com/appkatalog-linux-arm64.rpm` - fedora
	- download `https://downloads.example.com/appkatalog-linux-amd64.rpm`

	- download `https://downloads.example.com/appkatalog-freebsd-arm64.pkg`
	- download `https://downloads.example.com/appkatalog-freebsd-amd64.pkg`

- OR users install `App Katalog` using script
	- `curl -fsSL https://downloads.example.com/appkatalog.sh | sh` - Linux, BSDs, macOS
	- `irm https://downloads.example.com/appkatalog.ps1 | iex` - Windows

- note: the fixed names always point to the latest version; dated copies stay beside them, for example `appkatalog-2026.11.26-linux-amd64.deb`
- note: for a branded edition the files carry your brand's name (`examplestore-windows-amd64.msi`); you build them with `App Katalog Packager` and upload them

- users run your branded `App Katalog` that shows and install only your apps (one registry, users can't add others)

### how it works - listed for you (you host, appkatalog.net lists)
- publish `https://example.com/appkatalog/` with registry info you get from `App Katalog Packager`
- tell `appkatalog.net` about your registry: name it in your domain's proof file (`appkatalog-packager registry proof site/ --proof appkatalog.json`, published at `https://example.com/.well-known/appkatalog.json`), then `appkatalog-packager registry submit https://example.com/appkatalog/` (listed automatically once your keys and domain check out)
- users install `App Katalog` using install package
	- download `https://codemodify.net/appkatalog/appkatalog-windows-arm64.msi`
	- download `https://codemodify.net/appkatalog/appkatalog-windows-amd64.msi`

	- download `https://codemodify.net/appkatalog/appkatalog-macos-arm64.pkg`
	- download `https://codemodify.net/appkatalog/appkatalog-macos-amd64.pkg`

	- download `https://codemodify.net/appkatalog/appkatalog-linux-arm64.pkg.tar.zst` - arch
	- download `https://codemodify.net/appkatalog/appkatalog-linux-amd64.pkg.tar.zst`

	- download `https://codemodify.net/appkatalog/appkatalog-linux-arm64.deb` - debian/ubuntu
	- download `https://codemodify.net/appkatalog/appkatalog-linux-amd64.deb`

	- download `https://codemodify.net/appkatalog/appkatalog-linux-arm64.rpm` - fedora
	- download `https://codemodify.net/appkatalog/appkatalog-linux-amd64.rpm`

	- download `https://codemodify.net/appkatalog/appkatalog-freebsd-arm64.pkg`
	- download `https://codemodify.net/appkatalog/appkatalog-freebsd-amd64.pkg`

- OR users install `App Katalog` using script
	- `curl -fsSL https://codemodify.net/appkatalog/appkatalog.sh | sh` - Linux, BSDs, macOS
	- `irm https://codemodify.net/appkatalog/appkatalog.ps1 | iex` - Windows

- users run `App Katalog`, search for your app and install it (it searches every registry `appkatalog.net`'s directory lists, merged; your files stay on your site)

### publishers: proven where they already are, no gatekeeper
- a publisher is its domain (`example.com`) or its forge account (`github.com/example`, `gitlab.com/example`, `codeberg.org/example`); nobody grants it, nobody signs it up
- it proves its signing key by publishing one small file, its proof file (`appkatalog-packager key new --publisher example.com` prints it):
	- a domain: `https://example.com/.well-known/appkatalog.json`
	- a forge account: `appkatalog.json` in its repository `wellknown` (`github.com/example/wellknown`), default branch
- App Katalog reads that file itself and checks the key in it; no registry and no store decides who a publisher is
- levels, by how many places serve the same file with the same key, each owner counted once:
	- **green**: the publisher's own address alone; installs exactly as any proven publisher
	- **gold**: one more place of another owner, for example the domain and a GitHub account
	- **platinum**: three or more
- add places with `appkatalog-packager key new ... --also github.com/example --also example.org`, or later `appkatalog-packager key proof appkatalog.json --also codeberg.org/example`; publish the same file at every location it prints
- subdomains of one domain count once, so does each forge account; a listed place that fails (missing, unreachable, another key) is named in the app's details and lowers the level
- a level never blocks an install: it tells people how widely the publisher stands behind its key

### unsigned on Windows and macOS (this release)
- the Windows `.msi` and the macOS `.pkg` are not code-signed in this release, on purpose and said openly; the downloads are still checked: each has its `.sha256` and its `.ed25519` signature, and the install scripts check them
- Windows: SmartScreen may say "Windows protected your PC" when you open the `.msi` downloaded from a browser; its first screen offers only "Don't run": click "More info" (it then names the `.msi`, publisher "Unknown publisher"), then "Run anyway"
- macOS: the `.pkg` is not notarized: on macOS 15 and later opening it says "“appkatalog-macos-amd64.pkg” Not Opened" (Apple could not verify it is free of malware); click "Done", then open System Settings, Privacy & Security, where it says the `.pkg` "was blocked to protect your Mac", click "Open Anyway" and confirm with your password; on macOS 14 and earlier right-click (or Control-click) the `.pkg`, choose "Open", then "Open" again
- the install scripts (`appkatalog.sh`, `appkatalog.ps1`) download with curl and PowerShell, so these warnings do not show for them

### after install
- `App Katalog` updates itself
- the install packages and scripts install `App Katalog` for the whole machine; apps install per user, or for everyone when run as admin
- `Run` offers the app's UIs: Window, Terminal, Browser (your app's manifest marks each command `"ui": "gui"`, `"tui"` or `"wui"`)
- an app that needs a system library (libmpv, WebKitGTK) declares it; `App Katalog` checks before installing and shows the command for the system's package manager, with Retry (it never runs sudo)
