package main

import (
	"fmt"
	_ "gitlab.com/gitlab-org/gitlab-runner/executors/step"
	"gitlab.com/gitlab-org/gitlab-runner/common"
)

func main() {
	names := common.GetExecutorNames()
	fmt.Printf("Registered executors: %v\n", names)
	
	// Check if step is in the list
	for _, name := range names {
		if name == "step" {
			fmt.Println("✅ Step executor found in registered executor names!")
			return
		}
	}
	fmt.Println("❌ Step executor NOT found in registered executor names!")
}