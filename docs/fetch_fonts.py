"""Verify the bundled, pinned Vazirmatn documentation assets offline.

Vazirmatn v33.003 is distributed under the SIL Open Font License.
"""
import argparse
import hashlib
from pathlib import Path

ASSETS = {
    "Vazirmatn[wght].woff2": "4e3fa217d38fdafc1fea4414ceb58ca5e662cf0ab5fa735a8c8c20e8b42cad92",
    "OFL.txt": "e6f4ce7b6c830d5a25a4f8ac777c267cd7d3c180bc2a7150ca57cbb9b280c4b7",
}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--directory", type=Path, default=Path(__file__).resolve().parent / "fonts")
    directory = parser.parse_args().directory
    for name, digest in ASSETS.items():
        path = directory / name
        if not path.is_file() or hashlib.sha256(path.read_bytes()).hexdigest() != digest:
            parser.exit(1, f"Missing or invalid bundled font asset: {path}\n")
    print("Bundled Vazirmatn assets verified.")


if __name__ == "__main__":
    main()
