import unittest

from utils import find_platform_by_go_target


class PlatformTests(unittest.TestCase):
    def test_macos_wheel_tags(self):
        for arch, tag in (
            ("amd64", "macosx_13_0_x86_64"),
            ("arm64", "macosx_13_0_arm64"),
        ):
            with self.subTest(arch=arch):
                platform = find_platform_by_go_target("darwin", arch)
                self.assertEqual(platform.wheel_platform, tag)
