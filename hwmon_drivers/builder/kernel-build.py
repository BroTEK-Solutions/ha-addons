"""Print the build identity (`uname -v`) of an x86 bzImage.

The setup header's kernel_version field holds "RELEASE (USER@HOST) VERSION",
where VERSION is what `uname -v` reports on the running kernel: the build
number, flags and build timestamp. Two kernels with the same release and
config but built from different sources differ here.
"""

from __future__ import annotations

import struct
import sys
from pathlib import Path

image = Path(sys.argv[1]).read_bytes()
if image[0x202:0x206] != b"HdrS":
    raise SystemExit("not an x86 bzImage")
(offset,) = struct.unpack_from("<H", image, 0x20E)
text = image[offset + 0x200 :].split(b"\0", 1)[0].decode()
_, separator, version = text.partition(") #")
if not separator:
    raise SystemExit(f"unrecognised kernel version string {text!r}")
print(f"#{version}")
