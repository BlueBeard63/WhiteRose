import io
import json
from pathlib import Path
import sys
import tarfile
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from benchday import tools


def executable(path, data=b"test native executable"):
    path.write_bytes(data)
    path.chmod(0o700)
    return str(path)


class BenchmarkToolTests(unittest.TestCase):
    def test_checksum_requires_one_exact_platform_archive_entry(self):
        digest = "a" * 128
        name = "linux-x86_64/en-US/firefox-test.tar.xz"
        self.assertEqual(tools.checksum_entry(digest + "  " + name, name), digest)
        for text in ("", "invalid  " + name, (digest + "  " + name + "\n") * 2,
                     digest + "  other-platform/archive"):
            with self.assertRaisesRegex(RuntimeError, "unambiguous"):
                tools.checksum_entry(text, name)

    def test_signature_requires_success_expected_release_key_and_no_revocation(self):
        status = "[GNUPG:] VALIDSIG signing-subkey 2026-12-23 0 0 4 0 1 10 00 " + tools.MOZILLA_RELEASE_KEY
        with patch.object(tools.subprocess, "run", return_value=SimpleNamespace(returncode=0, stdout=status)):
            tools.verify_signature(Path("private-keyring"), Path("signature"), Path("archive"))
        for code, output in ((1, status), (0, status.replace(tools.MOZILLA_RELEASE_KEY, "another-key")),
                             (0, status + "\n[GNUPG:] REVKEYSIG revoked-key"), (0, "")):
            with patch.object(tools.subprocess, "run", return_value=SimpleNamespace(returncode=code, stdout=output)):
                with self.assertRaisesRegex(RuntimeError, "signature verification failed"):
                    tools.verify_signature(Path("private-keyring"), Path("signature"), Path("archive"))

    def test_explicit_native_pair_is_selected_without_downloads(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            browser = executable(root / "firefox")
            driver = executable(root / "geckodriver")
            with patch.object(tools, "download", side_effect=AssertionError("must not download")):
                value, label = tools.browser_tools(browser, driver, root)
            self.assertEqual(value, {"firefox": browser, "geckodriver": driver})
            self.assertEqual(label, "explicit native pair")
            with self.assertRaisesRegex(ValueError, "together"):
                tools.browser_tools(browser, None, root)

    def test_snap_script_wrapper_is_rejected_without_executing_it(self):
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp) / "firefox"
            executable(path, b'#!/bin/sh\nexec /snap/bin/firefox "$@"\n')
            with self.assertRaisesRegex(ValueError, "Snap wrapper"):
                tools.native_executable(path)

    def test_prepared_binary_changes_are_rejected(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            paths = {name: executable(root / name) for name in ("firefox", "geckodriver")}
            value = {**paths, "binary_sha256": {
                name: tools.digest(Path(path), "sha256") for name, path in paths.items()
            }}
            (root / "selected.json").write_text(json.dumps(value))
            self.assertEqual(tools.browser_tools(directory=root)[0], paths)
            (root / "firefox").write_bytes(b"changed executable")
            with self.assertRaisesRegex(ValueError, "changed"):
                tools.browser_tools(directory=root)

    def test_prepared_paths_must_stay_in_private_tools_directory(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            owned = root / "owned"
            owned.mkdir()
            value = {"firefox": executable(root / "outside"), "geckodriver": "unused"}
            (owned / "selected.json").write_text(json.dumps(value))
            with self.assertRaisesRegex(ValueError, "outside"):
                tools.browser_tools(directory=owned)

    def test_tool_archive_is_filtered_and_wrong_top_level_rejected(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            archive = root / "archive.tar"
            with tarfile.open(archive, "w") as target:
                member = tarfile.TarInfo("geckodriver")
                member.size, member.mode = 3, 0o755
                target.addfile(member, io.BytesIO(b"bin"))
            output = root / "out"
            output.mkdir()
            tools.extract(archive, output, "geckodriver")
            self.assertEqual((output / "geckodriver").read_bytes(), b"bin")
            with self.assertRaisesRegex(RuntimeError, "Unexpected path"):
                tools.extract(archive, output, "firefox")

    def test_download_requires_https_before_any_io(self):
        with self.assertRaisesRegex(ValueError, "HTTPS"):
            tools.download("http://example.invalid/archive", Path("never-created"), 10)

    def test_source_build_is_locked_two_worker_private_and_records_distinct_provenance(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            project = root / "geckodriver-0.37.1"
            project.mkdir()
            (project / "Cargo.lock").write_text("test lock")
            metadata = {"version": {"num": "0.37.1", "yanked": False, "checksum": "a" * 64}}
            def download(_url, path, _maximum):
                path.write_text(json.dumps(metadata))
            with patch.object(tools, "download", side_effect=download), \
                    patch.object(tools, "digest", return_value="a" * 64), patch.object(tools, "extract"), \
                    patch.object(tools.subprocess, "run") as build, patch.object(tools.shutil, "copy2"):
                value = tools.build_driver(root, "0.37.1")
            command = build.call_args.args[0]
            self.assertIn("--locked", command)
            self.assertEqual(command[command.index("--jobs") + 1], "2")
            self.assertEqual(build.call_args.kwargs["env"]["CARGO_HOME"], str(root / "cargo-home"))
            self.assertEqual(value["source_sha256"], "a" * 64)
            self.assertIn("not the rejected release binary", value["note"])

    def test_failed_release_verification_never_extracts_or_runs_downloaded_code(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            def download(url, path, _maximum):
                if "firefox_versions" in url:
                    value = {"LATEST_FIREFOX_VERSION": "162.0.2"}
                elif "/releases/latest" in url:
                    value = {"tag_name": "v0.37.1"}
                else:
                    value = {}
                path.write_text(json.dumps(value))
            with patch.object(tools, "TOOLS", root), patch.object(tools.platform, "system", return_value="Linux"), \
                    patch.object(tools.platform, "machine", return_value="x86_64"), \
                    patch.object(tools.shutil, "which", return_value="/existing/gpg"), \
                    patch.object(tools.shutil, "disk_usage", return_value=SimpleNamespace(free=16 * 1024**3)), \
                    patch.object(tools, "download", side_effect=download), \
                    patch.object(tools.subprocess, "run"), \
                    patch.object(tools, "verify_signature", side_effect=RuntimeError("verification failed")), \
                    patch.object(tools, "extract") as extract, patch.object(tools, "build_driver") as build:
                with self.assertRaisesRegex(RuntimeError, "verification failed"):
                    tools.prepare()
            extract.assert_not_called()
            build.assert_not_called()
            self.assertFalse((root / "selected.json").exists())

    def test_low_disk_space_refuses_preparation_without_network_or_build(self):
        with tempfile.TemporaryDirectory() as temp:
            with patch.object(tools, "TOOLS", Path(temp)), \
                    patch.object(tools.platform, "system", return_value="Linux"), \
                    patch.object(tools.platform, "machine", return_value="x86_64"), \
                    patch.object(tools.shutil, "which", return_value="/existing/tool"), \
                    patch.object(tools.shutil, "disk_usage", return_value=SimpleNamespace(free=7 * 1024**3)), \
                    patch.object(tools, "download") as download, patch.object(tools, "build_driver") as build:
                with self.assertRaisesRegex(ValueError, "8 GiB"):
                    tools.prepare()
                with self.assertRaisesRegex(ValueError, "12 GiB"):
                    tools.prepare(build_from_source=True)
            download.assert_not_called()
            build.assert_not_called()
