package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

func testDirectoryWithFileContent(t *testing.T, filename, content string) (string, string) {
	t.Helper()

	dir := t.TempDir()
	path := filepath.Join(dir, filename)
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatalf("write configuration: %v", err)
	}

	return dir, path
}

func testChildDirectoryWithFileContentInParent(t *testing.T, filename, content string) (string, string) {
	t.Helper()

	parent, filePath := testDirectoryWithFileContent(t, filename, content)
	child := filepath.Join(parent, "child")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatalf("create child directory: %v", err)
	}

	return child, filePath
}

func testCanDetectFileInDirectory(t *testing.T, filename string) {
	t.Helper()

	dir, want := testDirectoryWithFileContent(t, filename, "")
	if got, err := directoryOrParentsContainsFile(dir, filename); err != nil {
		t.Fatal(err)
	} else if got != want {
		t.Fatalf("found %q, want %q", got, want)
	}
}

func testCanDetectFileInParentDirectory(t *testing.T, filename string) {
	t.Helper()

	child, want := testChildDirectoryWithFileContentInParent(t, filename, "")
	if got, err := directoryOrParentsContainsFile(child, filename); err != nil {
		t.Fatal(err)
	} else if got != want {
		t.Fatalf("found %q, want %q", got, want)
	}
}

func TestCanDetectPyProjectTOMLInParentDirectories(t *testing.T) {
	testCanDetectFileInParentDirectory(t, "pyproject.toml")
}

func TestCanDetectUvboxTOMLInParentDirectories(t *testing.T) {
	testCanDetectFileInParentDirectory(t, "uvbox.toml")
}

func testCanDetectFileMissingInDirectory(t *testing.T, filename string) {
	t.Helper()

	workingDirectory := t.TempDir()

	if foundPath, err := directoryOrParentsContainsFile(workingDirectory, filename); err != nil {
		t.Errorf("error while checking if test working directory contains %s file: %s", filename, err)
	} else if foundPath != "" {
		t.Fatalf("directory is not supposed to contain a %s file: %s", filename, workingDirectory)
	}
}

func TestCanDetectIfUvboxTOMLInDirectory(t *testing.T) {
	testCanDetectFileInDirectory(t, "uvbox.toml")
}

func TestCanDetectIfPyprojectTOMLInDirectory(t *testing.T) {
	testCanDetectFileInDirectory(t, "pyproject.toml")
}

func TestCanDetectUvboxTOMLMissingInDirectory(t *testing.T) {
	testCanDetectFileMissingInDirectory(t, "uvbox.toml")
}

func TestCanDetectPyprojectTOMLMissingInDirectory(t *testing.T) {
	testCanDetectFileMissingInDirectory(t, "pyproject.toml")
}

// TestLoadConfigurationFromCustomFile checks format detection for --config
// paths whose names do not identify their configuration format.
func TestLoadConfigurationFromCustomFile(t *testing.T) {
	// The top-level package distinguishes standalone fallback from an empty tool.uvbox.
	const input = `
[package]
name = "standalone"
[project]
name = "project"
`
	for _, tc := range []struct {
		name        string
		tool        string
		wantPackage string
	}{
		{"no tool.uvbox", "", "standalone"},
		{"explicit tool.uvbox", "[tool.uvbox]\nsomething = 'ok'", ""},
		{"implicit tool.uvbox", "[tool.uvbox.package]\nname = 'nested'", "nested"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, path := testDirectoryWithFileContent(t, "custom.toml", input+tc.tool)
			config, err := loadConfigurationFromFile(path)
			if err != nil {
				t.Fatal(err)
			}

			if got := config.Package.Name; got != tc.wantPackage {
				t.Fatalf("package name = %q, want %q", got, tc.wantPackage)
			}
		})
	}
}

// TestCustomFileRejectsInvalidToolUv guards the typed probe before standalone fallback.
func TestCustomFileRejectsInvalidToolUv(t *testing.T) {
	_, path := testDirectoryWithFileContent(t, "custom.toml", `
package.name = "standalone"
tool.uv.python-install-mirror = 42
`)
	_, err := loadConfigurationFromFile(path)
	want := "check for tool.uvbox: could not decode pyproject.toml file located at " + path
	if err == nil || !strings.HasPrefix(err.Error(), want) {
		t.Fatalf("expected a typed probe error for %s, got %v", path, err)
	}
}

func TestCanReadConfigPackageFromPyprojectTOML(t *testing.T) {
	content := `
		[project]
		name = "your_project_name"
		version = "0.1.0"
		description = "A short description of your project."
		authors = [
		    {name = "Your Name", email = "your.email@example.com"}
		]
		dependencies = [
		    "package_name>=1.0",
		]

		[build-system]
		requires = ["setuptools>=61.0"]
		build-backend = "setuptools.build_meta"

		[tool.uvbox.package]
		name = "my-package"
		script = "my.script:run"
	`
	_, pyprojectFile := testDirectoryWithFileContent(t, "pyproject.toml", content)

	// Parse tool.uvbox.package
	configuration, err := loadConfigurationFromPyprojectTOML(pyprojectFile)
	if err != nil {
		t.Errorf("error while parsing uvbox package configuration from pyproject.toml: %s", err)
	}

	packageConfiguration, err := configuration.ParsedPackageConfiguration()
	if err != nil {
		t.Errorf("error while parsing package configuration: %s", err)
	}

	// Check values
	packageNameValue := packageConfiguration.Name
	packageScriptValue := packageConfiguration.Script
	if packageNameValue != "my-package" {
		t.Errorf("decoded package name value should have been 'my-package', current is: %s", packageNameValue)
	}
	if packageScriptValue != "my.script:run" {
		t.Errorf("decoded package script value should bave been 'my.script:run', current is: %s", packageScriptValue)
	}
}

func assertConfiguredPackage(t *testing.T, workingDirectory, configPath, expectedPackageName, expectedPackageScriptName string) {
	configuration, err := loadConfigurationFromEitherCLIArgumentOrDetectedFile(workingDirectory, configPath)
	if err != nil {
		t.Errorf("could not load test configuration: %s", err)
	}
	assertPackageNameAndScriptFromConfiguration(t, configuration, expectedPackageName, expectedPackageScriptName)
}

func assertPackageNameAndScriptFromConfiguration(t *testing.T, configuration Configuration, expectedPackageName, expectedPackageScriptName string) {
	// Parse tool.uvbox.package
	packageConfiguration, err := configuration.ParsedPackageConfiguration()
	if err != nil {
		t.Errorf("error while parsing package configuration: %s", err)
	}

	// Check values
	packageNameValue := packageConfiguration.Name
	packageScriptValue := packageConfiguration.Script
	if packageNameValue != expectedPackageName {
		t.Errorf("decoded package name value should have been '%s', current is: %s", expectedPackageName, packageNameValue)
	}
	if packageScriptValue != "my.script:run" {
		t.Errorf("decoded package script value should bave been '%s', current is: %s", expectedPackageScriptName, packageScriptValue)
	}
}

func TestCanReadConfigPackageFromUvboxTOML(t *testing.T) {
	content := `
		[package]
		name = "my-package"
		script = "my.script:run"
	`

	// Directory with test configuration file
	_, uvboxFile := testDirectoryWithFileContent(t, "uvbox.toml", content)

	// Parse uvbox.toml
	configuration, err := loadConfigurationFromUvboxTOML(uvboxFile)
	if err != nil {
		t.Errorf("error while loading test pyproject.toml located at %s: %s", uvboxFile, err)
	}

	assertPackageNameAndScriptFromConfiguration(t, configuration, "my-package", "my.script:run")
}

func TestCanLoadUvboxTOMLFromCLIArgumentValue(t *testing.T) {
	content := `
		[package]
		name = "my-package"
		script = "my.script:run"
	`

	// Directory with test configuration file
	workingDirectory, uvboxFile := testDirectoryWithFileContent(t, "uvbox.toml", content)

	// Confirm parsed configuration is valid
	assertConfiguredPackage(t, workingDirectory, uvboxFile, "my-package", "my.script:run")
}

func TestCanLoadUvboxTOMLFromWorkingDirectory(t *testing.T) {
	content := `
		[package]
		name = "my-package"
		script = "my.script:run"
	`

	// Directory with test configuration file
	workingDirectory, _ := testDirectoryWithFileContent(t, "uvbox.toml", content)

	// Confirm parsed configuration is valid
	assertConfiguredPackage(t, workingDirectory, "", "my-package", "my.script:run")
}

func TestCanLoadUvboxTOMLFromWorkingDirectoryParent(t *testing.T) {
	content := `
		[package]
		name = "my-package"
		script = "my.script:run"
	`

	// Directory with test configuration file
	workingDirectory, _ := testChildDirectoryWithFileContentInParent(t, "uvbox.toml", content)

	// Confirm parsed configuration is valid
	assertConfiguredPackage(t, workingDirectory, "", "my-package", "my.script:run")
}

func TestCanLoadPyprojectTOMLFromCLIArgumentValue(t *testing.T) {
	content := `
		[project]
		name = "your_project_name"
		version = "0.1.0"
		description = "A short description of your project."
		authors = [
		    {name = "Your Name", email = "your.email@example.com"}
		]
		dependencies = [
		    "package_name>=1.0",
		]

		[build-system]
		requires = ["setuptools>=61.0"]
		build-backend = "setuptools.build_meta"

		[tool.uvbox.package]
		name = "my-package-from-pyproject"
		script = "my.script:run"
	`

	// Directory with test configuration file
	workingDirectory, pyprojectFile := testDirectoryWithFileContent(t, "pyproject.toml", content)

	// Confirm parsed configuration is valid
	assertConfiguredPackage(t, workingDirectory, pyprojectFile, "my-package-from-pyproject", "my.script:run")
}

func TestCanLoadPyprojectTOMLFromWorkingDirectory(t *testing.T) {
	content := `
		[project]
		name = "your_project_name"
		version = "0.1.0"
		description = "A short description of your project."
		authors = [
		    {name = "Your Name", email = "your.email@example.com"}
		]
		dependencies = [
		    "package_name>=1.0",
		]

		[build-system]
		requires = ["setuptools>=61.0"]
		build-backend = "setuptools.build_meta"

		[tool.uvbox.package]
		name = "my-package-from-pyproject"
		script = "my.script:run"
	`

	// Directory with test configuration file
	workingDirectory, _ := testDirectoryWithFileContent(t, "pyproject.toml", content)

	// Confirm parsed configuration is valid
	assertConfiguredPackage(t, workingDirectory, "", "my-package-from-pyproject", "my.script:run")
}

func TestCanLoadPyprojectTOMLFromWorkingDirectoryParent(t *testing.T) {
	content := `
		[project]
		name = "your_project_name"
		version = "0.1.0"
		description = "A short description of your project."
		authors = [
		    {name = "Your Name", email = "your.email@example.com"}
		]
		dependencies = [
		    "package_name>=1.0",
		]

		[build-system]
		requires = ["setuptools>=61.0"]
		build-backend = "setuptools.build_meta"

		[tool.uvbox.package]
		name = "my-package-from-pyproject"
		script = "my.script:run"
	`

	// Directory with test configuration file
	workingDirectory, _ := testChildDirectoryWithFileContentInParent(t, "pyproject.toml", content)

	// Confirm parsed configuration is valid
	assertConfiguredPackage(t, workingDirectory, "", "my-package-from-pyproject", "my.script:run")
}

func TestSaveConfigurationToDirectory(t *testing.T) {
	content := `
		[package]
		name = "my-package"
		script = "my.script:run"
	`

	// Directory with test configuration file
	workingDirectory, filePath := testDirectoryWithFileContent(t, "test.toml", content)

	// Use a custom filename so loading depends on the CLI flag.
	configuration, err := loadConfigurationFromEitherCLIArgumentOrDetectedFile(workingDirectory, filePath)
	if err != nil {
		t.Errorf("could not load test configuration: %s", err)
	}
	err = saveConfigurationToDirectory(configuration, workingDirectory, "copy.toml")
	if err != nil {
		t.Errorf("could not save configuration to directory %s: %s", workingDirectory, err)
	}

	// Load it back
	assertConfiguredPackage(t, workingDirectory, filepath.Join(workingDirectory, "copy.toml"), "my-package", "my.script:run")
}

func TestAppendUvPythonInstallMirror(t *testing.T) {
	content := `
		[project]
		name = "your_project_name"
		version = "0.1.0"
		description = "A short description of your project."
		authors = [
		    {name = "Your Name", email = "your.email@example.com"}
		]
		dependencies = [
		    "package_name>=1.0",
		]

		[build-system]
		requires = ["setuptools>=61.0"]
		build-backend = "setuptools.build_meta"

		[tool.uv]
		python-install-mirror = "https://mirror.com"

		[tool.uvbox.package]
		name = "my-package-from-pyproject"
		script = "my.script:run"
	`

	// Directory with test configuration file
	workingDirectory, _ := testDirectoryWithFileContent(t, "pyproject.toml", content)

	assertUvEnvironmentVariableInAutomaticallyFoundConfiguration(t, workingDirectory, "UV_PYTHON_INSTALL_MIRROR=https://mirror.com")
}

func TestAppendUvDefaultIndexUnnamed(t *testing.T) {
	content := `
		[project]
		name = "your_project_name"
		version = "0.1.0"
		description = "A short description of your project."
		authors = [
		    {name = "Your Name", email = "your.email@example.com"}
		]
		dependencies = [
		    "package_name>=1.0",
		]

		[build-system]
		requires = ["setuptools>=61.0"]
		build-backend = "setuptools.build_meta"

		[[tool.uv.index]]
		url = "https://default.com"
		default = true

		[tool.uvbox.package]
		name = "my-package-from-pyproject"
		script = "my.script:run"
	`

	// Directory with test configuration file
	workingDirectory, _ := testDirectoryWithFileContent(t, "pyproject.toml", content)

	assertUvEnvironmentVariableInAutomaticallyFoundConfiguration(t, workingDirectory, "UV_DEFAULT_INDEX=https://default.com")
}

func TestAppendUvDefaultIndexNamed(t *testing.T) {
	content := `
		[project]
		name = "your_project_name"
		version = "0.1.0"
		description = "A short description of your project."
		authors = [
		    {name = "Your Name", email = "your.email@example.com"}
		]
		dependencies = [
		    "package_name>=1.0",
		]

		[build-system]
		requires = ["setuptools>=61.0"]
		build-backend = "setuptools.build_meta"

		[[tool.uv.index]]
		name = "default-index"
		url = "https://default.com"
		default = true

		[tool.uvbox.package]
		name = "my-package-from-pyproject"
		script = "my.script:run"
	`

	// Directory with test configuration file
	workingDirectory, _ := testDirectoryWithFileContent(t, "pyproject.toml", content)

	assertUvEnvironmentVariableInAutomaticallyFoundConfiguration(t, workingDirectory, "UV_DEFAULT_INDEX=default-index=https://default.com")
}

func TestAppendUvIndexNamed(t *testing.T) {
	content := `
		[project]
		name = "your_project_name"
		version = "0.1.0"
		description = "A short description of your project."
		authors = [
		    {name = "Your Name", email = "your.email@example.com"}
		]
		dependencies = [
		    "package_name>=1.0",
		]

		[build-system]
		requires = ["setuptools>=61.0"]
		build-backend = "setuptools.build_meta"

		[[tool.uv.index]]
		name = "a-named-index"
		url = "https://named.com"

		[tool.uvbox.package]
		name = "my-package-from-pyproject"
		script = "my.script:run"
	`

	// Directory with test configuration file
	workingDirectory, _ := testDirectoryWithFileContent(t, "pyproject.toml", content)

	assertUvEnvironmentVariableInAutomaticallyFoundConfiguration(t, workingDirectory, "UV_INDEX=a-named-index=https://named.com")
}

func TestAppendUvIndexUnNamed(t *testing.T) {
	content := `
		[project]
		name = "your_project_name"
		version = "0.1.0"
		description = "A short description of your project."
		authors = [
		    {name = "Your Name", email = "your.email@example.com"}
		]
		dependencies = [
		    "package_name>=1.0",
		]

		[build-system]
		requires = ["setuptools>=61.0"]
		build-backend = "setuptools.build_meta"

		[[tool.uv.index]]
		url = "https://unnamed.com"

		[tool.uvbox.package]
		name = "my-package-from-pyproject"
		script = "my.script:run"
	`

	// Directory with test configuration file
	workingDirectory, _ := testDirectoryWithFileContent(t, "pyproject.toml", content)

	assertUvEnvironmentVariableInAutomaticallyFoundConfiguration(t, workingDirectory, "UV_INDEX=https://unnamed.com")
}

func TestAppendMultipleIndexesWithNamedDefault(t *testing.T) {
	content := `
		[project]
		name = "your_project_name"
		version = "0.1.0"
		description = "A short description of your project."
		authors = [
		    {name = "Your Name", email = "your.email@example.com"}
		]
		dependencies = [
		    "package_name>=1.0",
		]

		[build-system]
		requires = ["setuptools>=61.0"]
		build-backend = "setuptools.build_meta"

		[[tool.uv.index]]
		name = "default-named"
		url = "https://default.com"
		default = true

		[[tool.uv.index]]
		url = "https://unnamed.com"

		[[tool.uv.index]]
		name = "named"
		url = "https://named.com"

		[tool.uvbox.package]
		name = "my-package-from-pyproject"
		script = "my.script:run"
	`

	// Directory with test configuration file
	workingDirectory, _ := testDirectoryWithFileContent(t, "pyproject.toml", content)

	assertUvEnvironmentVariableInAutomaticallyFoundConfiguration(t, workingDirectory, "UV_INDEX=https://unnamed.com")
	assertUvEnvironmentVariableInAutomaticallyFoundConfiguration(t, workingDirectory, "UV_INDEX=named=https://named.com")
	assertUvEnvironmentVariableInAutomaticallyFoundConfiguration(t, workingDirectory, "UV_DEFAULT_INDEX=default-named=https://default.com")
}

func TestAppendMultipleIndexesWithUnnamedDefault(t *testing.T) {
	content := `
		[project]
		name = "your_project_name"
		version = "0.1.0"
		description = "A short description of your project."
		authors = [
		    {name = "Your Name", email = "your.email@example.com"}
		]
		dependencies = [
		    "package_name>=1.0",
		]

		[build-system]
		requires = ["setuptools>=61.0"]
		build-backend = "setuptools.build_meta"

		[[tool.uv.index]]
		url = "https://default.com"
		default = true

		[[tool.uv.index]]
		url = "https://unnamed.com"

		[[tool.uv.index]]
		name = "named"
		url = "https://named.com"

		[tool.uvbox.package]
		name = "my-package-from-pyproject"
		script = "my.script:run"
	`

	// Directory with test configuration file
	workingDirectory, _ := testDirectoryWithFileContent(t, "pyproject.toml", content)

	assertUvEnvironmentVariableInAutomaticallyFoundConfiguration(t, workingDirectory, "UV_INDEX=https://unnamed.com")
	assertUvEnvironmentVariableInAutomaticallyFoundConfiguration(t, workingDirectory, "UV_INDEX=named=https://named.com")
	assertUvEnvironmentVariableInAutomaticallyFoundConfiguration(t, workingDirectory, "UV_DEFAULT_INDEX=https://default.com")
}

func assertUvEnvironmentVariableInAutomaticallyFoundConfiguration(t *testing.T, workingDirectory, variable string) {
	configuration, err := loadConfigurationFromEitherCLIArgumentOrDetectedFile(workingDirectory, "")
	if err != nil {
		t.Errorf("could not load test configuration: %s", err)
	}

	assertUvEnvironmentVariableInConfiguration(t, configuration, variable)
}

func assertUvEnvironmentVariableInConfiguration(t *testing.T, configuration Configuration, variable string) {
	if !slices.Contains(configuration.Uv.Environment, variable) {
		t.Errorf("missing '%s' from configuration uv environment variables list '%v'", variable, configuration.Uv.Environment)
	}
}

// TestCertificateConfiguration checks bundle staging for both certificate table spellings.
func TestCertificateConfiguration(t *testing.T) {
	// The builder resolves relative bundle paths from the build directory.
	t.Chdir(t.TempDir())

	const bundleContents = "test bundle"
	if err := os.WriteFile("bundle.crt", []byte(bundleContents), 0600); err != nil {
		t.Fatal(err)
	}

	// Both config formats accept the documented table and its legacy spelling.
	tests := []struct {
		filename string
		table    string
	}{
		{filename: "uvbox.toml", table: "[certificates]"},
		{filename: "uvbox.toml", table: "[certs]"},

		{filename: "pyproject.toml", table: "[tool.uvbox.certificates]"},
		{filename: "pyproject.toml", table: "[tool.uvbox.certs]"},
	}

	for _, tc := range tests {
		t.Run(tc.filename+"/"+tc.table, func(t *testing.T) {
			// Select the input file just as the CLI does with --config.
			configPath := filepath.Join(t.TempDir(), tc.filename)
			input := tc.table + "\npath = 'bundle.crt'\n"
			if err := os.WriteFile(configPath, []byte(input), 0600); err != nil {
				t.Fatal(err)
			}

			config, err := loadConfigurationFromCLIOrCurrentDirectory(configPath)
			if err != nil {
				t.Fatal(err)
			}

			// Stage the files that Go will embed in the launcher.
			repo := t.TempDir()
			var b builder
			if err := b.insertFilesIntoBoxRepository(repo, config); err != nil {
				t.Fatal(err)
			}

			// The launcher embeds the bundle under a fixed filename.
			bundle, err := os.ReadFile(filepath.Join(repo, "ca-bundle.crt"))
			if err != nil {
				t.Fatal(err)
			}
			if string(bundle) != bundleContents {
				t.Fatalf("embedded bundle = %q, want %q", bundle, bundleContents)
			}

			// Every input spelling must produce the same Certs.Path field
			// so the launcher knows to use the embedded bundle.
			var embedded struct{ Certs CertificatesConfiguration }
			if _, err := toml.DecodeFile(filepath.Join(repo, "uvbox.toml"), &embedded); err != nil {
				t.Fatal(err)
			}

			if got := embedded.Certs.Path; got != "bundle.crt" {
				t.Fatalf("embedded Certs.Path = %q, want bundle.crt", got)
			}
		})
	}
}

func TestCertificateConfigurationRejectsConflictingPaths(t *testing.T) {
	// If both spellings point to different bundles, the builder cannot
	// safely choose which one to embed.
	tests := []struct {
		filename string
		input    string
	}{
		{
			filename: "uvbox.toml",
			input: `certificates.path = "a.crt"
certs.path = "b.crt"`,
		},
		{
			filename: "pyproject.toml",
			input: `[tool.uvbox]
certificates.path = "a.crt"
certs.path = "b.crt"`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.filename, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), tc.filename)
			if err := os.WriteFile(file, []byte(tc.input), 0600); err != nil {
				t.Fatal(err)
			}

			if _, err := loadConfigurationFromFile(file); err == nil {
				t.Fatal("expected conflicting certificate paths to fail")
			}
		})
	}
}

// TestVerifyChecksumEmbeddedConfiguration checks that embedding preserves all three
// verify-checksum states in both supported configuration formats.
func TestVerifyChecksumEmbeddedConfiguration(t *testing.T) {
	files := []struct {
		filename string
		table    string
	}{
		{"uvbox.toml", "[uv]"},
		{"pyproject.toml", "[tool.uvbox.uv]"},
	}

	for _, tc := range files {
		for _, value := range []string{"omitted", "true", "false"} {
			t.Run(tc.filename+"/"+value, func(t *testing.T) {
				// Load the setting from the source configuration.
				input := tc.table + "\n"
				if value != "omitted" {
					input += "verify-checksum = " + value
				}
				_, path := testDirectoryWithFileContent(t, tc.filename, input)
				config, err := loadConfigurationFromFile(path)
				if err != nil {
					t.Fatal(err)
				}

				// Embed the configuration in a fresh box repository.
				repo := t.TempDir()
				var b builder
				if err := b.insertFilesIntoBoxRepository(repo, config); err != nil {
					t.Fatal(err)
				}

				// Read back the generated uvbox.toml.
				embedded, err := loadConfigurationFromUvboxTOML(filepath.Join(repo, "uvbox.toml"))
				if err != nil {
					t.Fatal(err)
				}

				// An omitted setting must remain distinct from explicit false.
				got := embedded.Uv.VerifyChecksum
				switch {
				case value == "omitted" && got != nil:
					t.Errorf("verify-checksum = %t, want omitted", *got)
				case value != "omitted" && (got == nil || *got != (value == "true")):
					t.Errorf("embedded configuration did not preserve verify-checksum = %s", value)
				}
			})
		}
	}
}
