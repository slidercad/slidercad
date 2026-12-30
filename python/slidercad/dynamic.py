# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""Declaration-time checks for the functions that ``min=``, ``max=``, ``when=``, ``compatible=`` and
``callout=`` accept.

SliderCAD calls these functions (in its worker, on every value change). Building a dataclass in a
plain script never does, so the only thing worth catching early is a function that could not be
called the way SliderCAD will call it.
"""

from __future__ import annotations

from collections.abc import Callable
from typing import Any

from ._typing import safe_signature

# What each keyword's function receives, shown in the error so the fix is obvious.
_EXAMPLES = {
    1: "a function of the params, such as lambda p: p.width / 2",
    2: "a function of the preset and the params, such as lambda s, p: s.head_diameter <= p.ear_width",
}


def is_dynamic(value: Any) -> bool:
    """Whether a ``min``/``max``/``when``/``compatible``/``callout`` value is a function rather than a fixed value."""
    return callable(value) and not isinstance(value, type)


def check_function(fn: Any, keyword: str, arg_count: int) -> Callable[..., Any]:
    """Return ``fn`` if it can be called with ``arg_count`` positional arguments, else raise TypeError."""
    expected = f"{keyword}= must be {_EXAMPLES[arg_count]}"
    if not is_dynamic(fn):
        raise TypeError(f"{expected}, got {fn!r}")
    try:
        safe_signature(fn).bind(*([None] * arg_count))
    except TypeError:
        raise TypeError(f"{expected}; it takes the wrong number of arguments") from None
    except ValueError:  # a builtin whose signature cannot be read: trust it
        pass
    return fn
