#!/usr/bin/env python3
"""Validate PostgreSQL migration filenames and sequence numbers.

Every migration in migrations/postgres must use a unique four-digit sequence
number starting from the consolidated 0001_init.sql baseline.
"""
from pathlib import Path
import re
import sys

MIGRATION_NAME = re.compile(r"^[0-9]{4}_[a-z0-9_]+\.sql$")
BASELINE_NAME = "0001_init.sql"
DEFAULT_MIGRATION_DIR = Path(__file__).resolve().parents[1] / "migrations" / "postgres"


def validate_migrations(directory: Path):
    """Return migration validation errors for directory, if any."""
    try:
        names = sorted(path.name for path in directory.iterdir() if path.is_file() and path.suffix == ".sql")
    except OSError as exc:
        return [f"cannot read migration directory {directory}: {exc}"]

    errors = []
    sequences = {}
    for name in names:
        if not MIGRATION_NAME.fullmatch(name):
            errors.append(f"invalid migration filename {name!r}: expected NNNN_lower_snake_case.sql")
            continue
        number = int(name[:4])
        if number < 1:
            errors.append(f"invalid migration sequence {number:04d} in {name}: must be >= 0001")
            continue
        sequences.setdefault(number, []).append(name)

    if BASELINE_NAME not in names:
        errors.append(f"missing baseline migration {BASELINE_NAME}")
    for number, duplicates in sorted(sequences.items()):
        if len(duplicates) > 1:
            errors.append(f"duplicate migration sequence {number:04d}: {', '.join(duplicates)}")
    return errors


def main(argv=None):
    if argv is None:
        argv = sys.argv[1:]
    if len(argv) > 1:
        print("usage: check_postgres_migrations.py [migration-directory]", file=sys.stderr)
        return 2
    directory = Path(argv[0]) if argv else DEFAULT_MIGRATION_DIR
    errors = validate_migrations(directory)
    if errors:
        for error in errors:
            print(error, file=sys.stderr)
        return 1
    print(f"PostgreSQL migrations valid: {directory}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
