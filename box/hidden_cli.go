package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

func runHiddenCLI(b *Box, cfg Configuration) (int, error) {
	logger.Trace("Running hidden CLI command")

	// The launcher reports errors once. Installation failures need no usage text.
	var rootCmd = &cobra.Command{
		Use:           os.Args[0],
		SilenceErrors: true,
		SilenceUsage:  true,
		Short:         "Self management hidden commands",
		Args:          cobra.NoArgs,
	}

	var selfCmd = &cobra.Command{
		Use:   "self",
		Short: "Self management hidden commands",
		Args:  cobra.NoArgs,
	}

	var cacheCmd = &cobra.Command{
		Use:   "cache",
		Short: "Manage cache",
		Args:  cobra.NoArgs,
	}

	var cleanCacheCmd = &cobra.Command{
		Use:   "clean",
		Short: "Clean cache (uv)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			err := b.withInstallationLock(b.CleanCache)
			if err != nil {
				return fmt.Errorf("clean cache: %w", err)
			}

			fmt.Println("Cache cleaned. 🧹")
			return nil
		},
	}

	var pathCmd = &cobra.Command{
		Use:   "path",
		Short: "Display paths related to the installation",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Printf("data folder: %s\n", b.uvboxHomePath())
			fmt.Printf("configuration folder: %s\n", b.dedicatedConfigurationFolderPath())
			fmt.Printf("uv folder: %s\n", b.dedicatedUvFolderPath())
			fmt.Printf("uv tools directory: %s\n", b.uvToolDirPath())
			fmt.Printf("uv tools binaries directory: %s\n", b.uvToolBinDirPath())
		},
	}

	var installCmd = &cobra.Command{
		Use:   "install",
		Short: "Ensure the package is installed with the latest version",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			if yes, err := b.NeedsInstall(); err != nil {
				logger.Fatal("Failed to check if box needs install", logger.Args("error", err))
			} else if yes {
				logger.Trace("Installing box")
				if err := b.InstallWithSpinner(); err != nil {
					logger.Fatal("Failed to install box", logger.Args("error", err))
				}
			}
		},
	}

	var updateCmd = &cobra.Command{
		Use:   "update",
		Short: "Update the package to the latest available version",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return b.withInstallationLock(func() error {
				return runSelfUpdate(b, cfg)
			})
		},
	}

	exitCode := 0
	// A forwarded uv command can launch this box again. Holding the lock
	// across arbitrary user commands could deadlock the nested launch.
	var uvCmd = &cobra.Command{
		Use:                "uv",
		Short:              "Run uv executable with the isolated environment",
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			// Only standalone help belongs to the launcher.
			if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
				return cmd.Help()
			}

			// Consume the optional launcher separator, never uv's own separators.
			if len(args) > 0 && args[0] == "--" {
				args = args[1:]
			}

			var err error
			exitCode, err = b.RunUv(args)
			if err != nil {
				return fmt.Errorf("run uv: %w", err)
			}
			return nil
		},
	}

	var removeCmd = &cobra.Command{
		Use:   "remove",
		Short: "Remove installation",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			err := b.withInstallationLock(b.Uninstall)
			if err != nil {
				return fmt.Errorf("uninstall: %w", err)
			}

			fmt.Println("Removed. 👋")
			return nil
		},
	}

	cacheCmd.AddCommand(cleanCacheCmd)
	selfCmd.AddCommand(installCmd)
	selfCmd.AddCommand(updateCmd)
	selfCmd.AddCommand(removeCmd)
	selfCmd.AddCommand(cacheCmd)
	selfCmd.AddCommand(pathCmd)
	selfCmd.AddCommand(uvCmd)
	rootCmd.AddCommand(selfCmd)

	if err := rootCmd.Execute(); err != nil {
		return 1, err
	}
	return exitCode, nil
}

// runSelfUpdate reports the result of an explicit update. Unlike an automatic
// update at launch, a failed self update must return an error to the caller.
func runSelfUpdate(b *Box, cfg Configuration) error {
	preUpdateVersion, err := b.InstalledPackageVersion()
	if err != nil {
		return fmt.Errorf("get installed version of %s: %w", b.PackageName, err)
	}

	// An explicit update checks the version even when automatic updates are off.
	version, err := cfg.PackageVersion(b.clients.version)
	if err != nil {
		return fmt.Errorf("check version for %s: %w", b.PackageName, err)
	}

	err = b.InstallPackageWithSpinner(version, cfg.PackageConstraintsFileURL(version))
	if err != nil {
		return err
	}

	postUpdateVersion, err := b.InstalledPackageVersion()
	if err != nil {
		return fmt.Errorf("get installed version of %s: %w", b.PackageName, err)
	}

	if preUpdateVersion == postUpdateVersion {
		fmt.Println("Already up-to-date. 🎉")
	} else {
		fmt.Printf("Updated from %s to %s. 🚀\n", preUpdateVersion, postUpdateVersion)
	}
	return nil
}
