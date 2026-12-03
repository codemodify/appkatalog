# App Katalog: first steps

App Katalog finds, installs and updates apps for you. It reads signed
registries (lists of apps their publishers sign), checks every download,
and keeps your apps up to date.

## installing it: the warnings on Windows and macOS

This release of App Katalog is not code-signed on Windows and macOS (said
openly; its downloads are checked by their `.sha256` and `.ed25519` files,
and the install scripts check them for you).

- **Windows:** opening the `.msi` you downloaded in a browser, SmartScreen
  may show "Windows protected your PC", with only **Don't run** offered.
  Click **More info**: it names the `.msi` and "Unknown publisher"; then
  click **Run anyway**.
- **macOS:** the `.pkg` is not notarized. On macOS 15 and later, opening
  it says "“appkatalog-macos-amd64.pkg” Not Opened": click **Done**, then
  open **System Settings**, **Privacy & Security**; it says the `.pkg`
  "was blocked to protect your Mac": click **Open Anyway** and give your
  password. On macOS 14 and earlier, right-click (or Control-click) the
  `.pkg`, pick **Open**, then **Open** again.
- The install scripts (`curl ... | sh`, `irm ... | iex`) show neither
  warning.

## starting it

- **In a window:** pick **App Katalog** in your desktop's menu, or run
  `appkatalog-gui`. At its first start it asks whether to start in the
  tray at every login; the tray icon offers Open, Update all and Quit.
- **In a terminal** (or over SSH): `appkatalog-tui`. `Alt+X` quits it.
- **In a browser:** run `appkatalog-wui &`, then `appkatalog-wui open`,
  which opens the page signed in by a one-time link.
- **On the command line:** `appkatalog` (or `appk`), for example
  `appkatalog search editor`.

Behind them runs `appkatalogd`, the daemon: it keeps the list of
registries and installed apps and does the installing and updating; the
UIs start it when it is not running.

## first things to do

App Katalog comes with appkatalog.net's registry, and finds the apps of
every registry appkatalog.net lists (their publishers host them; the
Settings' registries show each as "listed by appkatalog.net").

1. **Find an app.** Type in the search box (`Ctrl+F` takes you there).
   Apps with an update come first, then those installed, then the rest.
2. **Look at it.** Select a row and press `Enter` for its details: the
   Overview and the Versions tabs (`Left` and `Right` switch them).
3. **Install it.** `Ctrl+Enter` installs the row's app; on an installed
   app it updates it, or runs it. On the command line:
   `appkatalog install <app>`. If the app needs a library your system
   lacks (libmpv, for example), App Katalog says which and shows the
   command that installs it (`sudo apt install libmpv2`; on Windows
   `winget install --exact --id mpv.net`; on an Intel Mac MacPorts'
   `sudo port install mpv`, on Apple silicon `brew install mpv`); run it, then press **Retry**.
   App Katalog never runs it for you. It looks in the system's library
   folders and in those the app names for it (where mpv.net keeps libmpv
   on Windows, for example), never in the current folder.
4. **Run it.** **Run** starts the app. An app with several faces offers
   them in a small menu: **Desktop** (its desktop window), **Terminal**
   (in a terminal window) and **Web** (its web page in your browser, signed in);
   press the underlined letter or pick one.
5. **Keep apps up to date.** `Ctrl+Shift+U` updates every app that has
   an update (`appkatalog update --all` on the command line). `Ctrl+I`
   shows the installed apps only.
6. **Add a registry or change the settings.** `Ctrl+,` opens Settings:
   the theme, how often to check for updates, the cache's size, and the
   registries (add one by its URL).

To remove an app, select it and press `Delete`; it asks first.

## who made an app: the publisher's level

Every app is signed by its publisher, and App Katalog checks the
publisher's key at the publisher's own address (its domain, or its
GitHub, GitLab or Codeberg account) before the first install. The
details' Overview shows it on the **Status** line: a green check and
"proven", or a warning and what went wrong.

A proven publisher also carries a level:

- **Green**: proven at its own address. Most publishers are green, and a
  green app installs just as any other.
- **Gold**: the same key is also published in a second place with
  another owner (its domain and its GitHub account, for example).
- **Platinum**: three places or more.

The **Also at** lines list each further place and what App Katalog
found there: "proven", "the same owner as ...: counted once" (two
addresses of one domain or of one account count once), or "does not
count" and why (missing, unreachable, another key). App Katalog checks
the places in the background about once a day; the details never wait
for them. A level never stops an install. No one hands out levels: any
developer earns them by publishing the same proof file in more places.

## where your data lives

Apps are installed in `~/.appkatalog`, their commands in
`~/.appkatalog/bin`; appkatalog's own state and cache are in
`~/.data/appkatalog`, its config files in `~/.config/appkatalog`.

## removing App Katalog

`appkatalog uninstall` takes App Katalog away for you: every app it
installed for you (their data, a vault or your mail, stays unless you add `--data`), its service,
the tray's start at login, its PATH entries and its folders. Then remove
its package as it prints (`sudo apt remove appkatalog`, `sudo pacman -R
appkatalog`, `sudo pkg delete appkatalog`; on Windows Settings, Apps, App
Katalog, Uninstall). Removing only the package leaves your apps and
folders in your home.

## keys

The same keys in the window, the terminal and the browser.

| Key | Does |
| --- | --- |
| `Ctrl+F` | search |
| `Escape` | clear the search, or close a dialog |
| `Up` `Down` `PgUp` `PgDn` `Home` `End` | move in the list |
| `Enter` | the app's details |
| `Ctrl+Enter` | the app's main action: Install, Update or Run |
| `Ctrl+I` | installed apps only |
| `Ctrl+Shift+U` | update all |
| `F5` | refresh |
| `Ctrl+,` | Settings |
| `Delete` | remove the app (asks first) |
| `Ctrl+.` | cancel the app's running job |
| `Left` `Right` | the details' tabs |
| `Alt+X` | quit (the terminal UI) |

In a terminal without the kitty keyboard protocol, the `Ctrl` keys it
cannot send are also on `Alt` in place of `Ctrl` (`Alt+Enter` for
`Ctrl+Enter`, for example).

## help

- `appkatalog doctor` checks PATH, the daemon and the registries.
- `appkatalog --help` lists every command, and `appkatalog <command>
  --help` its options.
- [`readme.md`](readme.md) explains how registries work.
- The source: https://github.com/codemodify/appkatalog
