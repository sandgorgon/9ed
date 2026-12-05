#!/usr/bin/env python3
"""Inventory tools.

def not_a_function():
    this is inside the module docstring
"""

import os
import sys
from pathlib import Path

DEFAULT_DIR = Path("/tmp")
LIMIT: int = 10


# Load one item.
@cache
@trace(level=2)
def load(path):
    text = Path(path).read_text()
    return text.split("\n")


async def fetch(url):
    return await get(url)


class Store:
    """A store.

class NotAClass:
    """

    def add(self, item):
        self.items.append(item)


config = load(
    "config.txt",
)

print("ready")
for x in range(3):
    print(x)
else:
    pass

if __name__ == "__main__":
    main()
