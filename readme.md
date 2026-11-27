### appkatalog

- From the Greek `katalogos` - the list
- A white-label app registry + tooling to package/install/update apps
- The technology provides the mechanism
	- as a company to provide your customers an app that will let them install your products
	- as a community to provide own app store type experience to allow users install your products
- `appkatalog.net` - is a courtesy registry and sample how to do it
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

### how it works - hosted for you
- publish `https://example.com/appkatalog/` with registry info you get from `App Katalog Packager`
- tell `appkatalog.net` about your registry: `appkatalog-packager registry submit https://example.com/appkatalog/` (listed automatically once your keys and domain check out)
- users install `App Katalog` using install package
	- download `https://appkatalog.net/appkatalog-windows-arm64.msi`
	- download `https://appkatalog.net/appkatalog-windows-amd64.msi`

	- download `https://appkatalog.net/appkatalog-macos-arm64.pkg`
	- download `https://appkatalog.net/appkatalog-macos-amd64.pkg`

	- download `https://appkatalog.net/appkatalog-linux-arm64.pkg.tar.zst` - arch
	- download `https://appkatalog.net/appkatalog-linux-amd64.pkg.tar.zst`

	- download `https://appkatalog.net/appkatalog-linux-arm64.deb` - debian/ubuntu
	- download `https://appkatalog.net/appkatalog-linux-amd64.deb`

	- download `https://appkatalog.net/appkatalog-linux-arm64.rpm` - fedora
	- download `https://appkatalog.net/appkatalog-linux-amd64.rpm`

	- download `https://appkatalog.net/appkatalog-freebsd-arm64.pkg`
	- download `https://appkatalog.net/appkatalog-freebsd-amd64.pkg`

- OR users install `App Katalog` using script
	- `curl -fsSL https://appkatalog.net/appkatalog.sh | sh` - Linux, BSDs, macOS
	- `irm https://appkatalog.net/appkatalog.ps1 | iex` - Windows

- users run `App Katalog`, search for your app and install it (it searches `appkatalog.net` and every registry listed there, merged)

### after install
- `App Katalog` updates itself
- the install packages and scripts install `App Katalog` for the whole machine; apps install per user, or for everyone when run as admin
- `Run` offers the app's UIs: Window, Terminal, Browser (your app's manifest marks each command `"ui": "gui"`, `"tui"` or `"wui"`)
- an app that needs a system library (libmpv, WebKitGTK) declares it; `App Katalog` checks before installing and shows the command for the system's package manager, with Retry (it never runs sudo)
