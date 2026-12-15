//go:build selftest

package main

// Runs a script inside the real window and prints its result, so the GUI can be tested under Xvfb.
import (
	"fmt"
	"os"

	"natalia/desktop/webview"
)

func init() {
	testHook = func(w webview.WebView) {
		f := os.Getenv("NATALIA_SELFTEST")
		if f == "" {
			return
		}
		b, err := os.ReadFile(f)
		if err != nil {
			panic(err)
		}
		w.Init(string(b))
		w.Bind("__selftest_done", func(r string) {
			fmt.Println("RESULT " + r)
			os.Stdout.Sync()
			w.Dispatch(w.Terminate)
		})
	}
}
