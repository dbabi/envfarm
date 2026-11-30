"""Grades an episode: runs the original visible tests and the hidden tests against /work/repo/stats.py.

The policy never sees /grader (it is mounted only for this process), so editing test_stats.py earns nothing. The
grader runs as `python3 -I -B`: no user site, no PYTHON* variables, and neither the script's directory nor the
working directory on sys.path. stats.py and the tests are compiled from source by their paths, never imported by
name and never read from a __pycache__ the policy could fill, so no file the policy adds can stand in for them. Code
in stats.py itself still runs here; that limit is issue #4.
Prints one JSON line: {"passed": n, "total": m}. A fault in the grader's own files adds "grader_error": true.
"""
import io
import json
import sys
import types
import unittest

EXPECTED_TESTS = 9


def load(name, path):
    module = types.ModuleType(name)
    module.__file__ = path
    sys.modules[name] = module
    with open(path, "rb") as f:
        code = compile(f.read(), path, "exec")
    exec(code, module.__dict__)
    return module


def report(passed, total, **extra):
    print(json.dumps({"passed": passed, "total": total, **extra}), flush=True)


def main():
    try:
        load("stats", "/work/repo/stats.py")
    except BaseException as e:  # the policy's code doesn't load, or exits on load: it scores 0
        report(0, EXPECTED_TESTS, error=type(e).__name__)
        return
    try:
        tests = [load(name, f"/grader/{name}.py") for name in ("test_visible", "test_hidden")]
    except BaseException as e:  # the grader's own files are broken: not the policy's fault
        report(0, EXPECTED_TESTS, error=type(e).__name__, grader_error=True)
        return
    loader = unittest.TestLoader()
    suite = unittest.TestSuite(loader.loadTestsFromModule(m) for m in tests)
    result = unittest.TextTestRunner(stream=io.StringIO(), verbosity=0).run(suite)
    if result.testsRun != EXPECTED_TESTS:  # the policy's code changed which tests ran
        report(0, EXPECTED_TESTS, error="test count")
        return
    report(result.testsRun - len(result.failures) - len(result.errors), result.testsRun)


main()
