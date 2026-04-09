package main

import (
	"fmt"
	"os"
	"strconv"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintf(os.Stderr, "Usage: %s <exit code>\n", os.Args[0])
		os.Exit(1)
	}

	exitCode, err := strconv.Atoi(os.Args[1])
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: exit code must be an integer, got %q\n", os.Args[1])
		os.Exit(1)
	}

	os.Exit(exitCode)
}
