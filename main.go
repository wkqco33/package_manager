package main

import (
	_ "embed"
	"os"

	"github.com/wkqco33/package_manager/cmd"
)

//go:embed PACKAGE_GUIDE.md
var packageGuideContent string

func init() {
	cmd.PackageGuide = packageGuideContent
}

func main() {
	// cmd.Run reports the error through logger/ui and returns the exit code,
	// so structured AppError codes reach the user and the shell.
	os.Exit(cmd.Run(os.Args[1:]))
}
