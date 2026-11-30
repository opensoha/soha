from pathlib import Path
import tempfile
import unittest

import check_postgres_migrations as migrations


class PostgresMigrationGuardTests(unittest.TestCase):
    def check(self, names, legacy=frozenset()):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            for name in names:
                (root / name).write_text("SELECT 1;\n")
            return migrations.validate_migrations(root, legacy)

    def assert_rejected(self, names, message, legacy=frozenset()):
        errors = self.check(names, legacy)
        self.assertTrue(any(message in error for error in errors), errors)

    def test_valid_unique_post_0154_sequence(self):
        self.assertEqual(self.check([
            "0154_app_hosting.sql",
            "0155_app_hosting_b2.sql",
            "0158_plugin_distribution_source.sql",
            "0159_app_hosting_publication_visibility.sql",
            "0177_assistant_mesh_profile_defaults.sql",
        ]), [])

    def test_duplicate_post_0154_sequences_rejected(self):
        for number in ("0157", "0158", "0159"):
            with self.subTest(number=number):
                self.assert_rejected(
                    [f"{number}_first.sql", f"{number}_second.sql"],
                    f"duplicate migration sequence {number}",
                )

    def test_invalid_filenames_rejected(self):
        for name in ("0154_App_hosting.sql", "0155_bad-name.sql", "156_missing_digit.sql"):
            with self.subTest(name=name):
                self.assert_rejected([name], "invalid migration filename")

    def test_unauthorized_legacy_sequence_reuse_rejected(self):
        self.assert_rejected(
            ["0153_proxy_close_caller_input.sql", "0153_unapproved_clone.sql"],
            "unauthorized legacy migration 0153_unapproved_clone.sql",
            frozenset({"0153_proxy_close_caller_input.sql"}),
        )

    def test_removing_frozen_legacy_pair_rejected(self):
        legacy = frozenset({"0143_memory_backend_sync.sql", "0143_outpost_runtime_leases.sql"})
        self.assert_rejected(
            ["0143_memory_backend_sync.sql"],
            "missing frozen legacy migration 0143_outpost_runtime_leases.sql",
            legacy,
        )

    def test_repository_migrations_pass(self):
        root = Path(__file__).resolve().parents[1] / "migrations" / "postgres"
        self.assertEqual(migrations.validate_migrations(root), [])


if __name__ == "__main__":
    unittest.main()
