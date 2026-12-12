package main

import "github.com/spf13/cobra"

type buildOptions struct {
	configPath     string
	output         string
	nfpmConfig     string
	releaseVersion string
	noBanner       bool

	darwin, linux, windows bool
	amd64, arm64           bool
}

// registerFlags binds persistent root flags and both subcommands' local flags to o.
func (o *buildOptions) registerFlags(root, pypi, wheel *cobra.Command) {
	persistent := root.PersistentFlags()
	persistent.StringVar(&o.releaseVersion, "release-version", "0.0.0", "Specify a version for the binaries. Will be used for example for versioning linux packages.")
	persistent.BoolVar(&o.noBanner, "no-banner", false, "Do not display the banner")
	persistent.StringVar(&o.nfpmConfig, "nfpm", "", "Generate linux packages with the given nfpm configuration file")

	for _, cmd := range []*cobra.Command{pypi, wheel} {
		flags := cmd.Flags()
		flags.StringVarP(&o.configPath, "config", "c", "", "Configuration file")
		flags.StringVarP(&o.output, "output", "o", "dist", "Output directory")
		flags.BoolVarP(&o.darwin, "darwin", "d", false, "Build for darwin")
		flags.BoolVarP(&o.linux, "linux", "l", false, "Build for linux")
		flags.BoolVarP(&o.windows, "windows", "w", false, "Build for windows")
		flags.BoolVar(&o.amd64, "amd", false, "Build for AMD64")
		flags.BoolVar(&o.arm64, "arm", false, "build for ARM64")
	}
}
