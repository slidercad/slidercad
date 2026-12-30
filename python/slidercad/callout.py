# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""Validation for ``callout=``, the short always-visible note under a parameter or group."""

from __future__ import annotations

from collections.abc import Callable
from typing import Any, Literal, cast

from .dynamic import check_function, is_dynamic

CALLOUT_SEVERITIES = ("info", "warning", "critical")

CalloutSeverity = Literal["info", "warning", "critical"]
CalloutValue = str | tuple[CalloutSeverity, str]
CalloutInput = CalloutValue | Callable[[Any], CalloutValue | None]


def normalize_callout(value: Any) -> tuple[CalloutSeverity, str] | None:
    """A fixed callout as ``(severity, text)``, or None when it has no text to show.

    A plain string is an ``"info"`` callout. Raises TypeError or ValueError for anything else that
    is not a ``(severity, text)`` tuple.
    """
    if value is None:
        return None
    if isinstance(value, str):
        value = ("info", value)
    if not isinstance(value, tuple):
        raise TypeError(f"callout= must be a string, (severity, text) tuple, or function of the params, got {value!r}")
    if len(value) != 2:
        raise ValueError(f"callout= tuple must be (severity, text), got {len(value)} item(s)")
    severity, text = value
    if not isinstance(severity, str) or not isinstance(text, str):
        raise TypeError(f"callout= tuple must be (severity, text) strings, got ({severity!r}, {text!r})")
    if severity not in CALLOUT_SEVERITIES:
        if text in CALLOUT_SEVERITIES:
            raise ValueError(
                f"callout= tuple order is (severity, text), got ({severity!r}, {text!r}); "
                f"did you mean ({text!r}, {severity!r})?"
            )
        raise ValueError(
            f"callout= severity must be one of {', '.join(map(repr, CALLOUT_SEVERITIES))}, got {severity!r}"
        )
    text = text.strip()
    return (cast(CalloutSeverity, severity), text) if text else None


def check_callout(value: Any) -> tuple[CalloutSeverity, str] | Callable[..., Any] | None:
    """Validate ``callout=`` at field-definition time: a function must take the params, a fixed value is normalized."""
    return check_function(value, "callout", 1) if is_dynamic(value) else normalize_callout(value)
