import json
import subprocess
import unittest
from pathlib import Path
from unittest.mock import patch

import build_wheels


class BoxerVerificationTests(unittest.TestCase):
    def setUp(self):
        self.platform = build_wheels.find_platform_by_go_target("windows", "arm64")
        self.binary = Path("dist/uvbox.exe")
        self.info = {
            "GoVersion": "go1.27.5-X:nodwarf5",
            "Path": "github.com/AmadeusITGroup/uvbox/boxer",
            "Main": {"Path": "github.com/AmadeusITGroup/uvbox/boxer"},
            "Settings": [
                {"Key": "GOOS", "Value": "windows"},
                {"Key": "GOARCH", "Value": "arm64"},
                {"Key": "CGO_ENABLED", "Value": "0"},
            ],
        }
        output = patch("build_wheels.subprocess.check_output")
        self.output = output.start()
        self.addCleanup(output.stop)

    def test_records_toolchain_for_matching_artifact(self):
        self.output.return_value = json.dumps(self.info)
        with patch("builtins.print") as log:
            build_wheels.verify_boxer(self.binary, self.platform)
        self.assertIn(self.info["GoVersion"], str(log.call_args))
        self.assertEqual(
            self.output.call_args.args[0],
            ["go", "version", "-m", "-json", str(self.binary)],
        )

    def test_rejects_wrong_entry_point_even_in_same_module(self):
        self.info["Path"] += "/other"
        self.output.return_value = json.dumps(self.info)
        with self.assertRaisesRegex(ValueError, "Path"):
            build_wheels.verify_boxer(self.binary, self.platform)

    def test_rejects_wrong_or_missing_settings(self):
        for setting in self.info["Settings"]:
            for value in ("wrong", None):
                with self.subTest(key=setting["Key"], value=value):
                    settings = self.info["Settings"].copy()
                    settings.remove(setting)
                    if value is not None:
                        settings.append(dict(setting, Value=value))
                    self.output.return_value = json.dumps(
                        dict(self.info, Settings=settings)
                    )
                    with self.assertRaisesRegex(ValueError, setting["Key"]):
                        build_wheels.verify_boxer(self.binary, self.platform)

    def test_rejects_old_or_invalid_toolchain(self):
        for version in ("go1.26.99", "go1.9.0", "unknown", None):
            with self.subTest(version=version):
                self.info["GoVersion"] = version
                self.output.return_value = json.dumps(self.info)
                with self.assertRaisesRegex(ValueError, "GoVersion"):
                    build_wheels.verify_boxer(self.binary, self.platform)

    @patch("build_wheels.BUILD_DIR")
    def test_inspection_failure_stops_before_wheel_setup(self, build_dir):
        self.output.side_effect = subprocess.CalledProcessError(1, "go version")
        with self.assertRaises(subprocess.CalledProcessError):
            build_wheels.build_python_wheel(self.binary, self.platform, "1.0", "uvbox")
        build_dir.__truediv__.assert_not_called()
