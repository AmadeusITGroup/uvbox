package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func determineBuildName(executableName, platform string) string {
	buildName := executableName
	if platform == platformWindows {
		buildName = fmt.Sprintf("%s.exe", executableName)
	}
	return buildName
}

func goGenerate(repository, platform, arch string) error {
	generateCmd := exec.Command("go", "generate")
	generateCmd.Dir = repository
	generateCmd.Env = append(
		os.Environ(),
		fmt.Sprintf("PYOS=%s", platform),
		fmt.Sprintf("PYARCH=%s", arch),
	)
	if err := generateCmd.Run(); err != nil {
		return fmt.Errorf("failed to run go generate command: %w", err)
	}

	return nil
}

// buildGoflagsEnv returns the GOFLAGS environment entry for `go build`.
//
// The -ldflags=... entry is wrapped in single quotes so Go's GOFLAGS parser
// (cmd/internal/quoted.Split) keeps the whole ldflags expression as a single
// token. Without quoting, any ldflags string containing spaces — e.g.
// "-s -w -X main.INSTALL_WHEELS=yes" — is split on whitespace and the bare
// "-X" token is rejected as an unknown top-level flag with:
//
//	go: parsing $GOFLAGS: unknown flag -X
//
// The wheel build path broke silently on that exact shape when f19680f
// (PR #14) routed ldflags through GOFLAGS for Windows+uv/uvx compatibility.
//
// The quotes are part of the env-var value. No shell interprets them; Go's
// parser strips the wrapping quotes at init. The Windows fix from #14 is
// preserved — env-var transport was never the problem, CLI arg escaping was.
//
// Returns an error if ldflags contains a single quote, preventing future
// callers from silently smuggling in values that would break the wrapping.
// Current callers produce only hardcoded tokens, so this is a safety net.
func buildGoflagsEnv(ldflags string) (string, error) {
	if strings.ContainsRune(ldflags, '\'') {
		return "", fmt.Errorf("ldflags value must not contain single quotes: %q", ldflags)
	}
	return fmt.Sprintf("GOFLAGS='-ldflags=%s'", ldflags), nil
}

// goBuild compiles the launcher for the target. When installWheels is set,
// the launcher installs the embedded wheels at runtime.
func goBuild(repository, buildName, platform, arch string, installWheels bool) error {
	var outbuf, errbuf strings.Builder

	ldflags := "-s -w"
	if installWheels {
		ldflags += " -X main.INSTALL_WHEELS=yes"
	}

	// Use $GOFLAGS instead of CLI args because Windows fails to escape ldflags
	// correctly when uvbox is ran through uv/uvx (?!). See issue #7.
	// The value is single-quoted so Go's GOFLAGS parser keeps it as one token
	// even when it contains -X flags. See buildGoflagsEnv for details.
	goflagsEnv, err := buildGoflagsEnv(ldflags)
	if err != nil {
		return fmt.Errorf("failed to build GOFLAGS env: %w", err)
	}

	// Command
	cmd := exec.Command("go", "build", "-o", buildName)
	cmd.Dir = repository
	cmd.Env = append(
		os.Environ(),
		fmt.Sprintf("GOOS=%s", platform),
		fmt.Sprintf("GOARCH=%s", arch),
		"CGO_ENABLED=0",
		goflagsEnv,
	)
	cmd.Stdout = &outbuf
	cmd.Stderr = &errbuf

	// Run command
	if err := cmd.Run(); err != nil {
		stdout := outbuf.String()
		stderr := errbuf.String()
		return fmt.Errorf("failed to run go build command: %w\nstdout: %s\nstderr: %s", err, stdout, stderr)
	}

	return nil
}

func checkBuiltExecutableExists(repository, buildName string) (string, error) {
	executable := filepath.Join(repository, buildName)
	if _, err := os.Stat(executable); os.IsNotExist(err) {
		// On Windows host, Go may add .exe suffix even when cross-compiling for other platforms.
		// Check for the .exe variant if the original file wasn't found.
		if runtime.GOOS == "windows" && !strings.HasSuffix(buildName, ".exe") {
			executableWithExe := executable + ".exe"
			if _, exeErr := os.Stat(executableWithExe); exeErr == nil {
				return executableWithExe, nil
			}
		}
		return "", fmt.Errorf("could not find built executable at %s: %w", executable, err)
	} else if err != nil {
		return "", fmt.Errorf("could not read build executable file '%s' metadata: %w", executable, err)
	}

	return executable, nil
}

// compileExecutable prepares the files to embed, builds the launcher for the
// target and returns the path to the resulting executable.
func compileExecutable(repository, buildName, platform, arch string, installWheels bool) (string, error) {
	if err := goGenerate(repository, platform, arch); err != nil {
		return "", fmt.Errorf("failed to run go generate: %w", err)
	}

	if err := goBuild(repository, buildName, platform, arch, installWheels); err != nil {
		return "", fmt.Errorf("failed to run go build: %w", err)
	}

	executable, err := checkBuiltExecutableExists(repository, buildName)
	if err != nil {
		return "", fmt.Errorf("failed to find existing built executable after go build: %w", err)
	}

	return executable, nil
}
