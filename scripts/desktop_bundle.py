"""Pack only the Desktop manifest and a matching local Tessaro executable."""
from pathlib import Path
import sys
import tempfile
import zipfile


def pack(helper, output):
    manifest = Path(__file__).resolve().parents[1] / "adapters/desktop/manifest.json"
    if helper.is_symlink() or not helper.is_file() or not helper.stat().st_mode & 0o111:
        raise ValueError("expected a regular executable")
    with tempfile.TemporaryDirectory(dir=output.parent) as directory:
        archive = Path(directory) / "tessaro.mcpb"
        with zipfile.ZipFile(archive, "x") as bundle:
            for source, name, mode in [(manifest, "manifest.json", 0o644),
                                       (helper, "server/tessaro", 0o755)]:
                info = zipfile.ZipInfo(name)
                info.create_system = 3
                info.external_attr = (0o100000 | mode) << 16
                bundle.writestr(info, source.read_bytes(), compress_type=zipfile.ZIP_DEFLATED)
        archive.replace(output)


if __name__ == "__main__":
    pack(Path(sys.argv[1]), Path(sys.argv[2]))
