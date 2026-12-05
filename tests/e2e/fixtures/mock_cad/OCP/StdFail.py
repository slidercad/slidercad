"""Test-only mock OCP.StdFail module for control-plane E2E tests when real CAD is absent."""


class StdFail_NotDone(Exception):
    pass
