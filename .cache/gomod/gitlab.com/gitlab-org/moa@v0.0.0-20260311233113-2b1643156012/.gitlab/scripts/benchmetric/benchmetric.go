package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

type TestEvent struct {
	Time    string  `json:"Time"`
	Action  string  `json:"Action"`
	Package string  `json:"Package"`
	Test    string  `json:"Test"`
	Output  string  `json:"Output"`
	Elapsed float64 `json:"Elapsed"`
}

type BenchmarkResult struct {
	Name        string
	Package     string
	Procs       string
	Iterations  string
	NsPerOp     string
	BytesPerOp  string
	AllocsPerOp string
}

func main() {
	cmd := exec.Command("go", "test", "-run", "^$", "-json", "-bench=.", "-benchmem", "./...")
	cmd.Stderr = os.Stderr

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		panic(err)
	}
	if err := cmd.Start(); err != nil {
		panic(err)
	}

	decoder := json.NewDecoder(stdout)
	var results []BenchmarkResult
	for {
		var event TestEvent
		err := decoder.Decode(&event)
		if err == io.EOF {
			break
		}
		if err != nil {
			panic(err)
		}

		if event.Test != "" && strings.HasPrefix(event.Output, event.Test) {
			result := parseBenchmarkLine(event.Output, event.Package)
			if result != nil {
				results = append(results, *result)
			}
		}
	}

	if len(results) == 0 {
		return
	}

	// Write ns/op metrics
	fmt.Printf("# HELP golang_benchmark_ns_per_op Nanoseconds per operation\n")
	fmt.Printf("# TYPE golang_benchmark_ns_per_op gauge\n")
	for _, r := range results {
		fmt.Printf("golang_benchmark_ns_per_op{name=%q,package=%q,procs=%q} %v\n",
			r.Name, r.Package, r.Procs, r.NsPerOp)
	}

	// Write B/op metrics
	fmt.Printf("\n# HELP golang_benchmark_bytes_per_op Bytes allocated per operation\n")
	fmt.Printf("# TYPE golang_benchmark_bytes_per_op gauge\n")
	for _, r := range results {
		if r.BytesPerOp != "" {
			fmt.Printf("golang_benchmark_bytes_per_op{name=%q,package=%q,procs=%q} %v\n",
				r.Name, r.Package, r.Procs, r.BytesPerOp)
		}
	}

	// Write allocs/op metrics
	fmt.Printf("\n# HELP golang_benchmark_allocs_per_op Allocations per operation\n")
	fmt.Printf("# TYPE golang_benchmark_allocs_per_op gauge\n")
	for _, r := range results {
		if r.AllocsPerOp != "" {
			fmt.Printf("golang_benchmark_allocs_per_op{name=%q,package=%q,procs=%q} %v\n",
				r.Name, r.Package, r.Procs, r.AllocsPerOp)
		}
	}

	// Write iterations metrics
	fmt.Printf("\n# HELP golang_benchmark_iterations Total iterations run\n")
	fmt.Printf("# TYPE golang_benchmark_iterations gauge\n")
	for _, r := range results {
		fmt.Printf("golang_benchmark_iterations{name=%q,package=%q,procs=%q} %v\n",
			r.Name, r.Package, r.Procs, r.Iterations)
	}
}

func parseBenchmarkLine(line, pkg string) *BenchmarkResult {
	fields := strings.Fields(line)
	if len(fields) < 3 {
		return nil
	}

	if !strings.HasPrefix(fields[0], "Benchmark") {
		return nil
	}

	name, procs, found := strings.Cut(fields[0], "-")
	if !found {
		return nil
	}

	result := &BenchmarkResult{
		Name:       name,
		Package:    pkg,
		Procs:      procs,
		Iterations: fields[1],
		NsPerOp:    fields[2],
	}

	for i := 3; i < len(fields)-1; i++ {
		if fields[i+1] == "B/op" {
			result.BytesPerOp = fields[i]
		}
		if fields[i+1] == "allocs/op" {
			result.AllocsPerOp = fields[i]
		}
	}

	fmt.Fprint(os.Stderr, line)

	return result
}
