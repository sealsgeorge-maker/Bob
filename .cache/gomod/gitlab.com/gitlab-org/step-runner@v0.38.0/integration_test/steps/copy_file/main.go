package main

import (
	"fmt"
	"io"
	"os"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintf(os.Stderr, "Usage: %s <source> <destination>\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "Example: %s /path/to/input.txt /path/to/output.txt\n", os.Args[0])
		os.Exit(1)
	}

	source := os.Args[1]
	destination := os.Args[2]

	if source == "" {
		fmt.Fprintf(os.Stderr, "Error: source path cannot be empty\n")
		os.Exit(1)
	}

	if destination == "" {
		fmt.Fprintf(os.Stderr, "Error: destination path cannot be empty\n")
		os.Exit(1)
	}

	srcFile, err := os.Open(source)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: failed to open source file %s: %v\n", source, err)
		os.Exit(1)
	}
	defer func() {
		if err := srcFile.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "Warning: failed to close source file: %v\n", err)
		}
	}()

	dstFile, err := os.Create(destination)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: failed to create destination file %s: %v\n", destination, err)
		os.Exit(1)
	}
	defer func() {
		if err := dstFile.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "Warning: failed to close destination file: %v\n", err)
		}
	}()

	if _, err := io.Copy(dstFile, srcFile); err != nil {
		fmt.Fprintf(os.Stderr, "Error: failed to copy file: %v\n", err)
		os.Exit(1)
	}
}
