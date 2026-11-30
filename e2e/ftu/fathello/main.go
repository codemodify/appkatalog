// Command fat-hello is the first-time-user gate's second fat app (spec
// 2.5): a desktop-web fat program shipped without CEF, needing the CEF
// runtime App Katalog installed for its own GUI, so the gate sees one CEF
// on the machine shared by two apps. A window titled "Fat Hello". Test
// tooling only: never published.
//
// Build: CGO_ENABLED=1 go build -tags fat ./e2e/ftu/fathello
package main

import (
	"fmt"
	"os"

	desktopweb "goframework.io/desktop-web"
)

func main() {
	os.Exit(desktopweb.RunApp(os.Args, nil, func([]string) int {
		if err := desktopweb.ConfigureApp(desktopweb.BorderNative, false); err != nil {
			fmt.Fprintln(os.Stderr, "fat-hello:", err)
			return 1
		}
		folder, err := desktopweb.RuntimeFolder()
		if err != nil {
			fmt.Fprintln(os.Stderr, "fat-hello:", err)
			return 1
		}
		fmt.Fprintln(os.Stderr, "fat-hello: CEF from", folder)
		err = desktopweb.RunEmbedded(desktopweb.Config{Title: "Fat Hello", AppID: "test.fat.hello", Width: 400, Height: 300},
			desktopweb.EmbeddedContent{HTML: "<!doctype html><title>Fat Hello</title><h1>Fat Hello</h1><p>CEF shared through App Katalog.</p>"})
		if err != nil {
			fmt.Fprintln(os.Stderr, "fat-hello:", err)
			return 1
		}
		return 0
	}))
}
