//go:build teste

package main

// Só entra no programa com "go build -tags teste": roda um roteiro de teste dentro da janela de verdade.
import (
	"fmt"
	"os"

	"natalia/pc/webview"
)

func init() {
	ganchoTeste = func(w webview.WebView) {
		f := os.Getenv("NATALIA_TESTE")
		if f == "" {
			return
		}
		b, err := os.ReadFile(f)
		if err != nil {
			panic(err)
		}
		w.Init(string(b))
		w.Bind("__teste_fim", func(r string) {
			fmt.Println("RESULTADO " + r)
			os.Stdout.Sync()
			w.Dispatch(w.Terminate)
		})
	}
}
