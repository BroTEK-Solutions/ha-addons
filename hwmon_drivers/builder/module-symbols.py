"""Print "MODULE SYMBOL" for every obj-$(CONFIG_SYMBOL) += module.o in Kbuild Makefiles."""

from __future__ import annotations

import re
import sys
from pathlib import Path

LINE = re.compile(r"^obj-\$\(CONFIG_([A-Za-z0-9_]+)\)\s*[+:]?=\s*(.*)$")

for directory in sys.argv[1:]:
    text = (Path(directory) / "Makefile").read_text().replace("\\\n", " ")
    for line in text.splitlines():
        if match := LINE.match(line.strip()):
            for token in match.group(2).split():
                if token.endswith(".o"):
                    print(token.removesuffix(".o"), match.group(1))
