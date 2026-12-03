from pathlib import Path
from tempfile import TemporaryDirectory
import importlib.util
import unittest
from unittest import mock

ROOT = Path(__file__).resolve().parents[2]
SPEC = importlib.util.spec_from_file_location(
    "package_release_assets", ROOT / "deploy" / "production" / "package-release-assets.py"
)
ASSETS = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(ASSETS)


class PackageReleaseAssetsTest(unittest.TestCase):
    def test_server_mode_fails_closed_and_cli_only_still_hashes_the_binary(self):
        result = ASSETS.subprocess.CompletedProcess(args=[], returncode=0)

        def build(command, **_):
            Path(command[command.index("-o") + 1]).write_bytes(b"cli")
            return result

        with TemporaryDirectory() as directory:
            with mock.patch.object(ASSETS.subprocess, "run", side_effect=build):
                with self.assertRaises(SystemExit) as missing:
                    ASSETS.main("v5.1.0", directory)
                self.assertIn("missing or empty server archive", str(missing.exception))
                # The PR provenance job builds only the CLI; it must not require
                # a server archive, while still producing a portable checksum.
                ASSETS.main("v5.1.0", directory, None, True)
            gate = Path(directory) / "changeguard-gate-5-1-0-linux-amd64"
            self.assertEqual(gate.read_bytes(), b"cli")
            digest = ASSETS.hashlib.sha256(b"cli").hexdigest()
            self.assertEqual(gate.with_name(gate.name + ".sha256").read_text(encoding="ascii"),
                             f"{digest}  {gate.name}\n")
