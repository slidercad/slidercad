# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""Shared model/component/spec naming conventions for SliderCAD and its worker."""

from __future__ import annotations

import re


def identifier_stem(stem: str) -> str:
    """The file stem as it appears in Python names: characters a name cannot hold become underscores.

    A stem that is already an identifier is unchanged, so ``my_bracket.py`` takes ``create_my_bracket``;
    ``cable-clip.py`` takes ``create_cable_clip``.
    """
    return re.sub(r"\W", "_", stem, flags=re.ASCII)


def entrypoint_name(stem: str) -> str:
    """The function discovery treats as the model: ``create_<stem>``."""
    return f"create_{identifier_stem(stem)}"


def preview_name(stem: str) -> str:
    """The optional context-geometry function: ``preview_<stem>``."""
    return f"preview_{identifier_stem(stem)}"


def _stem_key(stem: str) -> str:
    """The stem with underscores dropped and case folded: what a Params class name is compared against."""
    return identifier_stem(stem).replace("_", "").lower()


def canonical_params_name(stem: str) -> str:
    """The Params class name SliderCAD suggests for a file stem: ``tslot_profile`` -> ``TslotProfileParams``.

    A class name cannot start with a digit, so a stem that does gets a ``Model`` prefix.
    """
    name = "".join(part.capitalize() for part in identifier_stem(stem).split("_")) + "Params"
    return f"Model{name}" if name[0].isdigit() else name


def is_params_name(name: str, stem: str) -> bool:
    """True for ``<Stem>Params`` in any capitalisation, so acronyms (``TSlotProfileParams``) need no special case."""
    return name.lower() in (f"{_stem_key(stem)}params", canonical_params_name(stem).lower())
