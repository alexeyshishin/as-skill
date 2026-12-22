package main

import (
	"fmt"
	"os"

	"github.com/alexeyshishin/as-skill/tools/internal/cli"
	"github.com/alexeyshishin/as-skill/tools/internal/iostreams"
)

func main() {
	if err := cli.Main(os.Args[1:], iostreams.Std()); err != nil {
		fmt.Fprintln(os.Stderr, "as-skill: error:", err)
		os.Exit(1)
	}
}
