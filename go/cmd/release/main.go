// Command release turns VERSION and COMMIT into a run-local plan and
// verifies the standalone artifacts for that exact release.
package main

import (
	"fmt"
	"os"

	"git.dageniusal.top/operator/source-control/go/internal/release"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	tag, commit := os.Getenv("VERSION"), os.Getenv("COMMIT")
	if len(args) == 1 && args[0] == "plan" {
		p, err := release.NewPlan(tag, commit)
		if err != nil {
			return err
		}
		data, err := p.JSON()
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(data)
		return err
	}
	if len(args) == 4 && args[0] == "validate" {
		return release.Validate(tag, commit, args[1], args[2], args[3])
	}
	return fmt.Errorf("usage: release plan | release validate PLAN ARTIFACT_DIR NEW_OUTPUT_DIR")
}
