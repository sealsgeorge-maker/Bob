package main

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintf(os.Stderr, "Usage: %s <seconds>\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "Example: %s 5\n", os.Args[0])
		os.Exit(1)
	}

	seconds, err := strconv.ParseFloat(os.Args[1], 64)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: invalid number of seconds: %v\n", err)
		os.Exit(1)
	}

	if seconds < 0 {
		fmt.Fprintf(os.Stderr, "Error: seconds must be non-negative\n")
		os.Exit(1)
	}

	fmt.Printf("Sleeping for %.2f seconds...\n", seconds)
	time.Sleep(time.Duration(seconds * float64(time.Second)))
	fmt.Println("Done sleeping")
}
