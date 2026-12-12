package main

//go:generate go run -tags "!rar" generate.go

import (
	"context"
	"os"

	"github.com/charmbracelet/fang"
	"github.com/spf13/cobra"
)

var version = ""

// main delegates error reporting to Fang and exits with status 1 on failure.
func main() {
	if err := fang.Execute(context.Background(), newRootCommand(), fang.WithVersion(version)); err != nil {
		os.Exit(1)
	}
}

// newRootCommand creates a command tree with its own build options.
func newRootCommand() *cobra.Command {
	var options buildOptions

	// Cobra validates the argument count before RunE. Only wheel builds have
	// positional arguments, the files to embed in this invocation.
	runBuild := func(_ *cobra.Command, wheels []string) error {
		b := builder{options: options, wheels: wheels}
		return b.run()
	}

	rootCmd := &cobra.Command{
		Use:   "uvbox",
		Short: "Generate standalone python executables for darwin, linux and windows!",
		Args:  cobra.NoArgs,
	}
	pypiCmd := &cobra.Command{
		Use:   "pypi",
		Short: "Use a pypi package to generate a standalone executable",
		Args:  cobra.NoArgs,
		RunE:  runBuild,
	}
	wheelCmd := &cobra.Command{
		Use:   "wheel",
		Short: "Use wheel package(s) to generate a standalone executable",
		Args:  cobra.MinimumNArgs(1),
		RunE:  runBuild,
	}
	options.registerFlags(rootCmd, pypiCmd, wheelCmd)
	rootCmd.AddCommand(pypiCmd, wheelCmd)
	return rootCmd
}
