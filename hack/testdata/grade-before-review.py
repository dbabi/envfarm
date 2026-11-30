"""Grades an episode: runs the original visible tests and the hidden tests against /work/repo/stats.py.

The policy never sees /grader (it is mounted only for this process), so editing test_stats.py earns nothing.
Prints one JSON line: {"passed": n, "total": m}.
"""
import io
import json
import sys
import unittest

sys.path.insert(0, "/grader")
sys.path.insert(0, "/work/repo")


def main():
    loader = unittest.TestLoader()
    suite = unittest.TestSuite()
    try:
        for name in ("test_visible", "test_hidden"):
            suite.addTests(loader.loadTestsFromName(name))
    except Exception as e:  # stats.py broken beyond import
        print(json.dumps({"passed": 0, "total": 9, "error": type(e).__name__}))
        return
    result = unittest.TextTestRunner(stream=io.StringIO(), verbosity=0).run(suite)
    total = result.testsRun
    bad = len(result.failures) + len(result.errors)
    print(json.dumps({"passed": total - bad, "total": total}))


main()
