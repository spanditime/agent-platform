package main

import (
	"fmt"
	"os"
)

func main() {
	mode := ""
	if len(os.Args) > 1 {
		mode = os.Args[1]
	}
	var err error
	switch mode {
	case "mock-inference":
		runMockInference()
		return
	case "worker-daemon":
		err = runWorkerDaemon()
	case "all":
		err = runCoreProbe()
	case "vault-probe":
		err = runVaultProbe()
	case "runner-probe":
		err = runRunnerProbe()
	case "n8n-probe":
		err = runN8NProbe()
	default:
		fmt.Fprintln(os.Stderr, "usage: compose-probe <all|mock-inference|worker-daemon|vault-probe|runner-probe|n8n-probe>")
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "compose probe failed: %v\n", err)
		os.Exit(1)
	}
}
