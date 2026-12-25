"""Explicit, verified, checkout-local Mozilla tools; never a system installer."""
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import platform
import re
import secrets
import shutil
import subprocess
import tarfile
import time
import urllib.request

ROOT = Path(__file__).resolve().parents[2]
TOOLS = ROOT / "build/bench-tools"
MOZILLA_RELEASE_KEY = "14F26682D0916CDD81E37B6D61B7B526D98F0353"


def download(url, path, maximum):
    if not url.startswith("https://"):
        raise ValueError("Tool downloads require HTTPS")
    began, count = time.monotonic(), 0
    request = urllib.request.Request(url, headers={"User-Agent": "WhiteRose-benchmark-tools"})
    with urllib.request.urlopen(request, timeout=30) as source, path.open("xb") as target:
        if not source.geturl().startswith("https://"):
            raise RuntimeError("Tool download was redirected away from HTTPS")
        while True:
            data = source.read(1024**2)
            if not data:
                break
            count += len(data)
            if count > maximum or time.monotonic() - began > 300:
                raise RuntimeError("Tool download exceeded its size/time limit")
            target.write(data)
    if not count:
        raise RuntimeError("Tool download was empty")


def digest(path, algorithm):
    with path.open("rb") as source:
        return hashlib.file_digest(source, algorithm).hexdigest()


def checksum_entry(text, name):
    entries = [line.split()[0] for line in text.splitlines()
               if len(line.split()) == 2 and line.split()[1].lstrip("*") == name]
    if len(entries) != 1 or not re.fullmatch(r"[0-9a-fA-F]{128}", entries[0]):
        raise RuntimeError("Mozilla checksum manifest lacks one unambiguous archive entry")
    return entries[0].lower()


def verify_signature(home, signature, data):
    value = subprocess.run(
        ["gpg", "--no-options", "--homedir", str(home), "--batch", "--no-auto-key-retrieve",
         "--status-fd", "1", "--verify", str(signature), str(data)],
        capture_output=True, text=True, timeout=30,
    )
    lines = [line.split() for line in value.stdout.splitlines()]
    valid = any(len(line) > 2 and line[1] == "VALIDSIG" and MOZILLA_RELEASE_KEY in line[2:] for line in lines)
    bad = any(len(line) > 1 and line[1] in (
        "BADSIG", "ERRSIG", "REVKEYSIG", "EXPKEYSIG", "EXPSIG", "KEYREVOKED"
    ) for line in lines)
    if value.returncode or not valid or bad:
        raise RuntimeError("Mozilla release signature verification failed; no tool will be executed")


def extract(archive, directory, top):
    if not hasattr(tarfile, "data_filter"):
        raise RuntimeError("Safe tool extraction requires Python's tarfile data filter")
    with tarfile.open(archive) as source:
        members, total = [], 0
        for member in source:
            name = PurePosixPath(member.name)
            if name.is_absolute() or ".." in name.parts or not name.parts or name.parts[0] != top:
                raise RuntimeError("Unexpected path in tool archive")
            total += member.size
            members.append(member)
            if len(members) > 20000 or total > 1024**3:
                raise RuntimeError("Tool archive exceeds its extraction limit")
        source.extractall(directory, members=members, filter="data")


def native_executable(path):
    path = Path(path).absolute()
    actual = path.resolve(strict=True)
    if not actual.is_file() or not os.access(actual, os.X_OK):
        raise ValueError("Selected browser tool is not executable")
    if (str(actual).startswith(("/snap/", "/var/lib/snapd/snap/"))
            or actual.name in ("snap", "snapd")):
        raise ValueError("Snap browser tools leave the private cap; use 'scripts/bench-day prepare-tools' "
                         "or explicitly select a native Firefox/geckodriver pair")
    with actual.open("rb") as source:
        prefix = source.read(8192)
    if prefix.startswith(b"#!") and b"/snap/bin/" in prefix:
        raise ValueError("Selected browser tool is a Snap wrapper; use 'scripts/bench-day prepare-tools'")
    return str(actual)


def browser_tools(firefox=None, geckodriver=None, directory=TOOLS):
    if bool(firefox) != bool(geckodriver):
        raise ValueError("Select --firefox and --geckodriver together")
    selected = directory / "selected.json"
    if firefox:
        paths, label = {"firefox": firefox, "geckodriver": geckodriver}, "explicit native pair"
    elif selected.exists():
        paths, label = json.loads(selected.read_text()), "prepared checkout-local pair (see recorded provenance)"
        for name in ("firefox", "geckodriver"):
            target = Path(paths[name]).resolve(strict=True)
            if not target.is_relative_to(directory.resolve()):
                raise ValueError("Prepared browser tool is outside the private tools directory")
            if digest(target, "sha256") != paths["binary_sha256"][name]:
                raise ValueError("Prepared browser executable changed; refusing to use it")
    else:
        paths, label = {name: shutil.which(name) for name in ("firefox", "geckodriver")}, "native PATH pair"
        if not all(paths.values()):
            raise ValueError("Native Firefox/geckodriver missing; explicitly prepare local tools first")
    return {name: native_executable(paths[name]) for name in ("firefox", "geckodriver")}, label


def browser_provenance(paths):
    result = {"binary_sha256": {name: digest(Path(path), "sha256") for name, path in paths.items()}}
    selected = TOOLS / "selected.json"
    if selected.exists():
        value = json.loads(selected.read_text())
        if all(Path(value[name]).resolve() == Path(path).resolve() for name, path in paths.items()):
            result.update({key: value[key] for key in (
                "firefox_version", "geckodriver_version", "release_key_fingerprint",
                "firefox_archive_sha512", "geckodriver_provenance"
            )})
    return result


def build_driver(directory, version):
    """Separate, explicitly approved source provenance; never trust a rejected binary."""
    metadata = directory / "geckodriver-crate.json"
    download(f"https://crates.io/api/v1/crates/geckodriver/{version}", metadata, 2 * 1024**2)
    value = json.loads(metadata.read_text())["version"]
    expected = value.get("checksum", "")
    if value["num"] != version or value["yanked"] or not re.fullmatch(r"[0-9a-f]{64}", expected):
        raise RuntimeError("Unexpected or withdrawn geckodriver source package")
    source = directory / f"geckodriver-{version}.crate"
    download(f"https://crates.io/api/v1/crates/geckodriver/{version}/download", source, 16 * 1024**2)
    if digest(source, "sha256") != expected:
        raise RuntimeError("Geckodriver source package checksum mismatch")
    extract(source, directory, f"geckodriver-{version}")
    project = directory / f"geckodriver-{version}"
    if not (project / "Cargo.lock").is_file():
        raise RuntimeError("Published driver source lacks a dependency lockfile")
    env = {**os.environ, "CARGO_HOME": str(directory / "cargo-home"), "CARGO_BUILD_JOBS": "2"}
    print(f"Building geckodriver {version} from checksummed source with two workers", flush=True)
    with (directory / "driver-build.log").open("x") as log:
        subprocess.run(
            ["cargo", "build", "--manifest-path", str(project / "Cargo.toml"), "--locked", "--release",
             "--jobs", "2", "--target-dir", str(directory / "target")],
            env=env, check=True, timeout=1500, stdout=log, stderr=subprocess.STDOUT,
        )
    shutil.copy2(directory / "target/release/geckodriver", directory / "geckodriver")
    return {"method": "local cargo build from Mozilla's published crates.io package",
            "source_version": version, "source_sha256": expected, "dependencies": "Cargo.lock with --locked",
            "note": "Registry HTTPS/checksum provenance, not the rejected release binary or its signature"}


def prepare(build_from_source=False):
    """Only this explicit subcommand performs downloads; runs/plans never do."""
    if platform.system() != "Linux" or platform.machine() != "x86_64":
        raise ValueError("Portable tool preparation currently supports Linux x86_64 only")
    if not shutil.which("gpg") or (build_from_source and not shutil.which("cargo")):
        raise ValueError("gpg (and cargo for source builds) must already be installed; no package was installed")
    TOOLS.mkdir(mode=0o700, parents=True, exist_ok=True)
    if (TOOLS / "selected.json").exists():
        paths, _label = browser_tools()
        return {"already_prepared": True, **paths}
    reserve = 12 if build_from_source else 8
    if shutil.disk_usage(TOOLS).free < reserve * 1024**3:
        raise ValueError(f"Tool preparation requires {reserve} GiB free space for downloads/builds and reserve")
    directory = TOOLS / ("mozilla-" + secrets.token_hex(8))
    directory.mkdir(mode=0o700)
    download("https://product-details.mozilla.org/1.0/firefox_versions.json",
             directory / "firefox_versions.json", 1024**2)
    download("https://api.github.com/repos/mozilla/geckodriver/releases/latest",
             directory / "geckodriver-release.json", 2 * 1024**2)
    firefox = json.loads((directory / "firefox_versions.json").read_text())["LATEST_FIREFOX_VERSION"]
    release = json.loads((directory / "geckodriver-release.json").read_text())
    tag = release["tag_name"]
    if not re.fullmatch(r"\d+\.\d+(?:\.\d+)?", firefox) or not re.fullmatch(r"v\d+\.\d+\.\d+", tag):
        raise RuntimeError("Unexpected Mozilla stable-release version")
    base = f"https://archive.mozilla.org/pub/firefox/releases/{firefox}/"
    home = directory / "gnupg"
    home.mkdir(mode=0o700)
    for name, maximum in (("KEY", 1024**2), ("SHA512SUMS", 16 * 1024**2), ("SHA512SUMS.asc", 16384)):
        download(base + name, directory / name, maximum)
    subprocess.run(["gpg", "--no-options", "--homedir", str(home), "--batch", "--import", str(directory / "KEY")],
                   check=True, capture_output=True, timeout=30)
    verify_signature(home, directory / "SHA512SUMS.asc", directory / "SHA512SUMS")
    relative = f"linux-x86_64/en-US/firefox-{firefox}.tar.xz"
    expected = checksum_entry((directory / "SHA512SUMS").read_text(), relative)
    print(f"Preparing Firefox {firefox}, geckodriver {tag}; no system installation", flush=True)
    archive = directory / "firefox.tar.xz"
    download(base + relative, archive, 256 * 1024**2)
    if digest(archive, "sha512") != expected:
        raise RuntimeError("Firefox archive checksum mismatch")
    name = f"geckodriver-{tag}-linux64.tar.gz"
    url = f"https://github.com/mozilla/geckodriver/releases/download/{tag}/{name}"
    if build_from_source:
        provenance = build_driver(directory, tag[1:])
    else:
        asset = next((item for item in release["assets"] if item["name"] == name), None)
        if not asset or asset["browser_download_url"] != url or not re.fullmatch(
                r"sha256:[0-9a-f]{64}", asset.get("digest") or ""):
            raise RuntimeError("GitHub release lacks the expected geckodriver asset/digest")
        driver = directory / name
        download(url, driver, 16 * 1024**2)
        download(url + ".asc", directory / (name + ".asc"), 16384)
        if "sha256:" + digest(driver, "sha256") != asset["digest"]:
            raise RuntimeError("Geckodriver archive checksum mismatch")
        verify_signature(home, directory / (name + ".asc"), driver)
        extract(driver, directory, "geckodriver")
        provenance = {"method": "Mozilla release signature and GitHub asset digest", "archive_sha256": asset["digest"]}
    # Firefox is extracted only after its signed checksum has passed.
    extract(archive, directory, "firefox")
    paths = {"firefox": str(directory / "firefox/firefox"), "geckodriver": str(directory / "geckodriver")}
    value = {"schema": 1, **paths, "firefox_version": firefox, "geckodriver_version": tag,
             "release_key_fingerprint": MOZILLA_RELEASE_KEY,
             "firefox_archive_sha512": expected, "geckodriver_provenance": provenance,
             "binary_sha256": {name: digest(Path(path), "sha256") for name, path in paths.items()}}
    for path in paths.values():
        native_executable(path)
    (directory / "tools.json").write_text(json.dumps(value, indent=2) + "\n")
    # Exclusive creation: never overwrite an unfamiliar selection or previous setup.
    with (TOOLS / "selected.json").open("x") as target:
        target.write(json.dumps(value, indent=2) + "\n")
    return value
