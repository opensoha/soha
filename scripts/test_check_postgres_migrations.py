from pathlib import Path
import tempfile
import unittest

import check_postgres_migrations as migrations


class PostgresMigrationGuardTests(unittest.TestCase):
    def check(self, names):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            for name in names:
                (root / name).write_text("SELECT 1;\n")
            return migrations.validate_migrations(root)

    def assert_rejected(self, names, message):
        errors = self.check(names)
        self.assertTrue(any(message in error for error in errors), errors)

    def test_valid_unique_sequence_from_baseline(self):
        self.assertEqual(self.check([
            "0001_init.sql",
            "0002_next_feature.sql",
            "0003_another_change.sql",
        ]), [])

    def test_duplicate_sequences_rejected(self):
        for number in ("0001", "0002", "0158"):
            with self.subTest(number=number):
                names = [f"{number}_first.sql", f"{number}_second.sql"]
                if number != "0001":
                    names.insert(0, "0001_init.sql")
                self.assert_rejected(
                    names,
                    f"duplicate migration sequence {number}",
                )

    def test_invalid_filenames_rejected(self):
        for name in ("0002_App_hosting.sql", "0002_bad-name.sql", "002_missing_digit.sql"):
            with self.subTest(name=name):
                self.assert_rejected(["0001_init.sql", name], "invalid migration filename")

    def test_missing_baseline_rejected(self):
        self.assert_rejected(
            ["0002_only_incremental.sql"],
            "missing baseline migration 0001_init.sql",
        )

    def test_repository_migrations_pass(self):
        root = Path(__file__).resolve().parents[1] / "migrations" / "postgres"
        self.assertEqual(migrations.validate_migrations(root), [])


if __name__ == "__main__":
    unittest.main()
