// LanHub is a self-hosted service dashboard with an MCP interface.
package main

import (
	"github.com/cdle/lanhub/internal/app"
	"log"
	"os"
)

func main() {
	if err := app.Run(os.Args[1:]); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
