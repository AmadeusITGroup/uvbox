package main

//go:generate go run -tags "!rar" generate.go

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"

	"github.com/charmbracelet/fang"
	"github.com/spf13/cobra"
)

var (
	version = ""
)

var NoBanner bool
var Config string
var Output string
var Nfpm string
var ReleaseVersion string

var Darwin bool
var Linux bool
var Windows bool

var Amd bool
var Arm bool

var WheelsToEmbed = []string{}

func main() {
	// UVBOX PYPI
	var pypiCmd = &cobra.Command{
		Use:   "pypi",
		Short: "Use a pypi package to generate a standalone executable",
		Args:  cobra.NoArgs,
		RunE:  runBuild,
	}
	pypiCmd.Flags().StringVarP(
		&Config, "config", "c", "", "Configuration file",
	)
	pypiCmd.Flags().StringVarP(
		&Output, "output", "o", "dist", "Output directory",
	)

	pypiCmd.Flags().BoolVarP(&Darwin, "darwin", "d", false, "Build for darwin")
	pypiCmd.Flags().BoolVarP(&Linux, "linux", "l", false, "Build for linux")
	pypiCmd.Flags().BoolVarP(&Windows, "windows", "w", false, "Build for windows")
	pypiCmd.Flags().BoolVarP(&Amd, "amd", "", false, "Build for AMD64")
	pypiCmd.Flags().BoolVarP(&Arm, "arm", "", false, "build for ARM64")

	// UVBOX WHEEL
	var wheelCmd = &cobra.Command{
		Use:   "wheel",
		Short: "Use wheel package(s) to generate a standalone executable",
		Args:  cobra.MinimumNArgs(1),
		RunE:  runBuild,
	}

	wheelCmd.Flags().StringVarP(
		&Config, "config", "c", "", "Configuration file",
	)
	wheelCmd.Flags().StringVarP(
		&Output, "output", "o", "dist", "Output directory",
	)
	wheelCmd.Flags().BoolVarP(&Darwin, "darwin", "d", false, "Build for darwin")
	wheelCmd.Flags().BoolVarP(&Linux, "linux", "l", false, "Build for linux")
	wheelCmd.Flags().BoolVarP(&Windows, "windows", "w", false, "Build for windows")
	wheelCmd.Flags().BoolVarP(&Amd, "amd", "", false, "Build for AMD64")
	wheelCmd.Flags().BoolVarP(&Arm, "arm", "", false, "build for ARM64")

	// UVBOX
	var rootCmd = &cobra.Command{
		Use:   "uvbox",
		Short: "Generate standalone python executables for darwin, linux and windows!",
		Args:  cobra.NoArgs,
	}
	rootCmd.AddCommand(pypiCmd)
	rootCmd.AddCommand(wheelCmd)
	rootCmd.PersistentFlags().StringVarP(&ReleaseVersion, "release-version", "", "0.0.0", "Specify a version for the binaries. Will be used for example for versioning linux packages.")
	rootCmd.PersistentFlags().BoolVarP(&NoBanner, "no-banner", "", false, "Do not display the banner")
	rootCmd.PersistentFlags().StringVarP(&Nfpm, "nfpm", "", "", "Generate linux packages with the given nfpm configuration file")

	err := fang.Execute(context.Background(), rootCmd, fang.WithVersion(version))
	if err != nil {
		os.Exit(1)
	}
}

// Cobra validates the argument count before calling this handler. PyPI
// builds have no positional arguments. Wheel builds pass the files to embed.
func runBuild(_ *cobra.Command, wheels []string) error {
	if err := validateBuildInputs(wheels); err != nil {
		return err
	}

	WheelsToEmbed = wheels
	return run()
}

func validateBuildInputs(wheels []string) error {
	if Output == "" {
		return errors.New("output directory is required")
	}

	if _, err := exec.LookPath("go"); err != nil {
		return fmt.Errorf("go is required to build boxes: %w", err)
	}

	// With no platform flags, the builder targets every OS, including Linux.
	buildLinux := Linux || (!Darwin && !Windows)
	if Nfpm != "" && buildLinux {
		if _, err := exec.LookPath("nfpm"); err != nil {
			return fmt.Errorf("nfpm is required to build Linux packages: %w", err)
		}
	}

	for _, wheel := range wheels {
		info, err := os.Stat(wheel)
		if err != nil {
			return fmt.Errorf("check wheel %q: %w", wheel, err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("wheel %q must be a regular file", wheel)
		}
	}
	return nil
}
