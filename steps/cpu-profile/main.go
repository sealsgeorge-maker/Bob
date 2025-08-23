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
	var outputFile string
	flag.StringVar(&outputFile, "output-file", "", "Output file path")
	flag.Parse()

	args := flag.Args()
	
	var output *os.File
	if outputFile != "" {
		var err error
		output, err = os.Create(outputFile)
		if err != nil {
			os.Exit(1)
		}
		defer output.Close()
	} else {
		output = os.Stdout
	}

	if len(args) == 0 {
		epochMillis := time.Now().UnixMilli()
		fmt.Fprintf(output, `{"name":"epoch_millis","value":"%d"}`, epochMillis)
	} else if len(args) == 1 {
		previousMillis, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil {
			os.Exit(1)
		}
		
		currentMillis := time.Now().UnixMilli()
		elapsedMillis := currentMillis - previousMillis
		cpuMillis := elapsedMillis * int64(runtime.NumCPU())
		
		fmt.Fprintf(output, `{"name":"cpu_millis","value":"%d"}`, cpuMillis)
		fmt.Fprintf(output, "\n")
		fmt.Fprintf(output, `{"name":"cpu_count","value":"%d"}`, runtime.NumCPU())
	} else {
		os.Exit(1)
	}
}