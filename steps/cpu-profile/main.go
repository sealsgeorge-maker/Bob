package main

import (
	"flag"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"time"
)

func main() {
	fmt.Fprintf(os.Stderr, "[DEBUG] Starting cpu-profile binary\n")
	fmt.Fprintf(os.Stderr, "[DEBUG] Command line args: %v\n", os.Args)
	
	var outputFile string
	flag.StringVar(&outputFile, "output-file", "", "Output file path")
	flag.Parse()

	args := flag.Args()
	fmt.Fprintf(os.Stderr, "[DEBUG] Parsed args: %v\n", args)
	fmt.Fprintf(os.Stderr, "[DEBUG] Output file: %s\n", outputFile)
	
	var output *os.File
	if outputFile != "" {
		var err error
		output, err = os.Create(outputFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[DEBUG] Failed to create output file %s: %v\n", outputFile, err)
			os.Exit(1)
		}
		defer output.Close()
		fmt.Fprintf(os.Stderr, "[DEBUG] Created output file successfully\n")
	} else {
		output = os.Stdout
		fmt.Fprintf(os.Stderr, "[DEBUG] Using stdout for output\n")
	}

	if len(args) == 0 {
		fmt.Fprintf(os.Stderr, "[DEBUG] Mode 1: Getting current timestamp\n")
		epochMillis := time.Now().UnixMilli()
		fmt.Fprintf(os.Stderr, "[DEBUG] Epoch millis: %d\n", epochMillis)
		fmt.Fprintf(output, `{"name":"epoch_millis","value":"%d"}`, epochMillis)
		fmt.Fprintf(os.Stderr, "[DEBUG] Mode 1 completed successfully\n")
	} else if len(args) == 1 {
		fmt.Fprintf(os.Stderr, "[DEBUG] Mode 2: Calculating CPU millis from timestamp %s\n", args[0])
		previousMillis, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[DEBUG] Failed to parse timestamp %s: %v\n", args[0], err)
			os.Exit(1)
		}
		
		currentMillis := time.Now().UnixMilli()
		elapsedMillis := currentMillis - previousMillis
		cpuCount := runtime.NumCPU()
		cpuMillis := elapsedMillis * int64(cpuCount)
		
		fmt.Fprintf(os.Stderr, "[DEBUG] Current: %d, Previous: %d, Elapsed: %d, CPU count: %d, CPU millis: %d\n", 
			currentMillis, previousMillis, elapsedMillis, cpuCount, cpuMillis)
		
		fmt.Fprintf(output, `{"name":"cpu_millis","value":"%d"}`, cpuMillis)
		fmt.Fprintf(output, "\n")
		fmt.Fprintf(output, `{"name":"cpu_count","value":"%d"}`, cpuCount)
		fmt.Fprintf(os.Stderr, "[DEBUG] Mode 2 completed successfully\n")
	} else {
		fmt.Fprintf(os.Stderr, "[DEBUG] Invalid number of arguments: %d\n", len(args))
		os.Exit(1)
	}
}