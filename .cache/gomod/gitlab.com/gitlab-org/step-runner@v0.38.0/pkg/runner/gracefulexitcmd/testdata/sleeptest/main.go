package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"syscall"
	"time"
)

func main() {
	mode := flag.String("mode", "handle", "handle: exit on signal, ignore: ignore signal, sleep: just sleep")
	marker := flag.String("marker", "", "path to marker file to write PID to once running")
	childMarker := flag.String("child-marker", "", "if set, spawn a child that writes its PID to this path")
	flag.Parse()

	sig := syscall.SIGTERM
	if runtime.GOOS == "windows" {
		sig = syscall.SIGINT
	}

	switch *mode {
	case "handle":
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, sig)
		go func() {
			s := <-ch
			fmt.Println("got signal", s, "exiting...")
			os.Exit(0)
		}()
	case "ignore":
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, sig)
		go func() {
			for {
				s := <-ch
				fmt.Println("ignoring signal", s)
			}
		}()
	case "sleep":
		// No signal handling, just sleep.
	}

	if *childMarker != "" {
		child := exec.Command(os.Args[0], "--mode=sleep", "--marker="+*childMarker)
		// Redirect I/O to devNull so the child doesn't die indirectly from
		// pipe closure. We intentionally do NOT detach the child into a new
		// session/process group — it should inherit the parent's process
		// group so the runner can kill the entire tree.
		child.Stdin = bytes.NewReader(nil)
		child.Stdout = io.Discard
		child.Stderr = io.Discard
		if err := child.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "failed to start child: %v\n", err)
			os.Exit(1)
		}
	}

	if *marker != "" {
		_ = os.WriteFile(*marker, []byte(fmt.Sprintf("%d", os.Getpid())), 0o644)
	}

	time.Sleep(30 * time.Second)
}
