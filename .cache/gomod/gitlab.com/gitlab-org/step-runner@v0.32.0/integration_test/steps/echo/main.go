package main

import (
	"encoding/json"
	"fmt"
	"os"
)

func main() {
	if len(os.Args) < 4 || len(os.Args)%2 != 0 {
		fmt.Fprintf(os.Stderr, "Usage: %s <file_path> <name> <value> [name value ...]\n", os.Args[0])
		os.Exit(1)
	}

	filePath := os.Args[1]
	file, err := os.OpenFile(filePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: failed to open file %s: %v\n", filePath, err)
		os.Exit(1)
	}
	defer func() {
		if err := file.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "Warning: failed to close file: %v\n", err)
		}
	}()

	for i := 2; i < len(os.Args); i += 2 {
		name := os.Args[i]
		value := os.Args[i+1]
		output := map[string]string{"name": name, "value": value}
		jsonBytes, err := json.Marshal(output)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: failed to marshal JSON: %v\n", err)
			os.Exit(1)
		}
		if _, err := fmt.Fprintln(file, string(jsonBytes)); err != nil {
			fmt.Fprintf(os.Stderr, "Error: failed to write to file: %v\n", err)
			os.Exit(1)
		}
		fmt.Print(value)
	}
}
