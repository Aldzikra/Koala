package main

import (
	"io"
	"log"
	"os"

	"github.com/aldzikra/koala/internal/cli"
)

func main() {
	// The Gemini SDK prints through the standard logger, which would corrupt the
	// UI. Koala reports those errors itself and logs through slog.
	log.SetOutput(io.Discard)

	if err := cli.Execute(); err != nil {
		cli.PrintError(err.Error())
		os.Exit(1)
	}
}
