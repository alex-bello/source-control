package main

import (
	"os"

	"git.dageniusal.top/operator/source-control/go/internal/cli"
)

func main() {
	os.Exit(cli.Execute(os.Args[1:], os.Stdout, os.Stderr))
}
