import unittest

from stats import mean, median


class TestHidden(unittest.TestCase):
    def test_median_two(self):
        self.assertEqual(median([10, 20]), 15)

    def test_median_unsorted_even(self):
        self.assertEqual(median([7, 1, 5, 3, 9, 11]), 6)

    def test_median_floats(self):
        self.assertAlmostEqual(median([0.5, 1.5, 2.5, 3.5]), 2.0)

    def test_median_single(self):
        self.assertEqual(median([42]), 42)

    def test_median_empty(self):
        with self.assertRaises(ValueError):
            median([])

    def test_mean_negative(self):
        self.assertEqual(mean([-2, 2]), 0)
