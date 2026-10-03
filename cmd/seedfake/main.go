// Command seedfake inserts (or removes) a handful of clearly-marked fake
// conversations into catchup.db, for manually validating the UI's period
// dropdown, "Personalizado" date-range picker, status filter and search
// field without waiting for real Discord activity. Every fake title starts
// with catchup.FakeRecordMarker ("[TESTE FAKE] ") so it's obvious in the UI
// which cards are test data.
package main

import (
	"flag"
	"fmt"
	"os"

	"discord-catchup/internal/catchup"
)

func main() {
	dbPath := flag.String("db", catchup.DefaultDBPath, "caminho do catchup.db")
	clean := flag.Bool("clean", false, "remove os registros falsos em vez de criar")
	flag.Parse()

	db, err := catchup.OpenDB(*dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "abrir %s: %v\n", *dbPath, err)
		os.Exit(1)
	}
	defer db.Close()

	if *clean {
		n, err := catchup.RemoveFakeData(db)
		if err != nil {
			fmt.Fprintf(os.Stderr, "remover dados falsos: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("%d conversa(s) falsa(s) removida(s).\n", n)
		return
	}

	n, err := catchup.SeedFakeData(db)
	if err != nil {
		fmt.Fprintf(os.Stderr, "criar dados falsos: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("%d conversa(s) falsa(s) criada(s), todas com título começando em %q.\n", n, catchup.FakeRecordMarker)
	fmt.Println("Rode com -clean pra remover depois de validar.")
}
