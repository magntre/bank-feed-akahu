package main

import (
	"fmt"
	"io"
	"os"
)

const usage = "usage: bank-feed-akahu <command>\nno command is built yet"

func main() {
	os.Exit(run(os.Stderr))
}

func run(stderr io.Writer) int {
	fmt.Fprintln(stderr, usage)
	return 2
}
