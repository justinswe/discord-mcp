package main

import (
	"fmt"
	"io"
	"os"
)

const serviceName = "discord-mcp"

var version = "development"

func run(out io.Writer, buildVersion string) error {
	_, err := fmt.Fprintln(out, serviceName, buildVersion)
	return err
}

func main() {
	if err := run(os.Stdout, version); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
