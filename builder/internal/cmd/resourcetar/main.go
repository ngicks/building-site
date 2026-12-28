// Command resourcetar packs a resource dir into the tar that the builder
// module embeds.
package main

import (
	"fmt"
	"os"

	"github.com/ngicks/building-site/builder/internal/resourcetar"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "resourcetar:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("usage: resourcetar <output tar> <resource dir>")
	}
	return resourcetar.WriteFile(args[0], args[1])
}
