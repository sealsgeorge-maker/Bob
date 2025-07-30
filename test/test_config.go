package main

import (
	"fmt"
	"log"

	"github.com/BurntSushi/toml"
	"gitlab.com/gitlab-org/gitlab-runner/common"
)

func main() {
	var config common.Config
	
	// Test parsing our sample configuration
	_, err := toml.DecodeFile("sample_config.toml", &config)
	if err != nil {
		log.Fatalf("Failed to parse configuration: %v", err)
	}
	
	fmt.Println("Configuration parsed successfully!")
	fmt.Printf("Found %d runners\n", len(config.Runners))
	
	for i, runner := range config.Runners {
		fmt.Printf("Runner %d:\n", i+1)
		fmt.Printf("  Name: %s\n", runner.Name)
		fmt.Printf("  Executor: %s\n", runner.Executor)
		
		if runner.Step != nil && runner.Step.Step != "" {
			fmt.Printf("  Step: %s\n", runner.Step.Step)
		}
		fmt.Println()
	}
}