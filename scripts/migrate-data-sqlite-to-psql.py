#!/usr/bin/env python3
# NOTICE: AI GENERATED
"""
Copy all openwrt-controller data from SQLite into its PostgreSQL database.

The PostgreSQL connection (OWC_PSQL_*) is read from the controller's config file.
Stop the controller before running this. PostgreSQL must already contain the
tables: start the controller once with OWC_DB_DRIVER=postgres to create them.

Everything happens in one transaction: on any error PostgreSQL is left unchanged.
The SQLite file is only read.
"""
import argparse, os, re, sqlite3, subprocess, sys, tempfile
from urllib.parse import quote

DEFAULT_CONFIG = "/etc/openwrt-controller/config"
PSQL = ["psql", "-X", "-q", "-w", "-v", "ON_ERROR_STOP=1"]
TIME = re.compile(r"^(\d{4}-\d\d-\d\d)[ T](\d\d:\d\d(?::\d\d(?:\.\d+)?)?) ?(Z|[+-]\d\d:?\d\d)?(?: .*)?$")


def parse_args():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("sqlite_file", help="SQLite database to copy, e.g. /var/local/openwrt-controller/controller_sqlite.db")
    p.add_argument("-c", "--config", default=DEFAULT_CONFIG, metavar="PATH",
                   help="controller config file (default: %(default)s)")
    p.add_argument("--overwrite", action="store_true",
                   help="replace ALL data in PostgreSQL even if it already contains devices")
    if len(sys.argv) == 1:
        p.print_help()
        sys.exit(1)
    return p.parse_args()


def load_config(path):
    """Read a KEY=value file (systemd EnvironmentFile style)."""
    conf = {}
    try:
        with open(path, encoding="utf-8") as f:
            for line in f:
                line = line.strip()
                if not line or line[0] in "#;" or "=" not in line:
                    continue
                key, val = (x.strip() for x in line.split("=", 1))
                if len(val) >= 2 and val[0] == val[-1] and val[0] in "'\"":
                    val = val[1:-1]
                conf[key] = val
    except OSError as e:
        sys.exit(f"Cannot read config file: {e}")
    return conf


def set_connection(conf):
    """Hand the connection to psql via its environment, with the controller's own defaults."""
    for pgvar, key, default in (
        ("PGHOST", "OWC_PSQL_HOST", "localhost"),
        ("PGPORT", "OWC_PSQL_PORT", "5432"),
        ("PGUSER", "OWC_PSQL_USER", "openwrt-controller"),
        ("PGPASSWORD", "OWC_PSQL_PASSWORD", ""),
        ("PGDATABASE", "OWC_PSQL_DB", "openwrt-controller"),
        ("PGSSLMODE", "OWC_PSQL_SSLMODE", "disable"),
        ("PGSSLROOTCERT", "OWC_ROOT_CA_CERT", ""),
    ):
        os.environ.pop(pgvar, None)
        if conf.get(key) or default:
            os.environ[pgvar] = conf.get(key) or default


def query(sql):
    r = subprocess.run(PSQL + ["-At", "-F", "\t", "-c", sql], capture_output=True, text=True)
    if r.returncode:
        sys.exit("PostgreSQL error: " + r.stderr.strip())
    return [line.split("\t") for line in r.stdout.splitlines()]


def ident(name):
    return '"' + name.replace('"', '""') + '"'


def convert(val, pgtype, where):
    if val is None:
        return r"\N"
    if isinstance(val, bytes):
        val = "\\x" + val.hex() if pgtype == "bytea" else val.decode("utf-8")
    if pgtype == "boolean":
        key = str(val).lower()
        if key not in ("0", "1", "true", "false"):
            sys.exit(f"{where}: unexpected boolean {val!r}")
        val = "t" if key in ("1", "true") else "f"
    elif pgtype.startswith("timestamp"):
        m = TIME.match(str(val))
        if not m:
            sys.exit(f"{where}: unexpected timestamp {val!r}")
        val = f"{m[1]} {m[2]}{(m[3] or 'Z').replace('Z', '+00')}"
    val = str(val)
    if "\0" in val:
        sys.exit(f"{where}: contains a NUL byte, which PostgreSQL cannot store")
    return val.replace("\\", "\\\\").replace("\n", "\\n").replace("\r", "\\r").replace("\t", "\\t")


def main():
    args = parse_args()
    if not os.path.isfile(args.sqlite_file):
        sys.exit(f"SQLite file not found: {args.sqlite_file}")
    set_connection(load_config(args.config))
    print("Target: {PGUSER}@{PGHOST}:{PGPORT}/{PGDATABASE}".format(**os.environ))
    src = sqlite3.connect(f"file:{quote(os.path.abspath(args.sqlite_file))}?mode=ro", uri=True)
    src.execute("BEGIN")

    pg = {}
    for t, c, typ in query("SELECT table_name, column_name, data_type FROM information_schema.columns "
                           "WHERE table_schema = 'public' ORDER BY table_name, ordinal_position"):
        pg.setdefault(t, {})[c] = typ
    if "devices" not in pg:
        sys.exit("No tables in PostgreSQL yet - start the controller once with OWC_DB_DRIVER=postgres first.")
    if query("SELECT count(*) FROM devices")[0][0] != "0" and not args.overwrite:
        sys.exit("PostgreSQL already contains devices. Use --overwrite to replace ALL data in it.")

    lite = [r[0] for r in src.execute(
        "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite\\_%' ESCAPE '\\'")]
    todo = {}
    for t in lite:
        cols = [r[1] for r in src.execute(f"PRAGMA table_info({ident(t)})")]
        missing = cols if t not in pg else [c for c in cols if c not in pg[t]]
        for c in missing:
            if src.execute(f"SELECT 1 FROM {ident(t)} WHERE {ident(c)} IS NOT NULL LIMIT 1").fetchone():
                sys.exit(f"{t}.{c} has data but does not exist in PostgreSQL. "
                         "Use the same controller version for both databases.")
        if t in pg:
            todo[t] = [c for c in cols if c in pg[t]]

    # parents before children, so foreign keys are checked as usual
    deps = query("SELECT DISTINCT c.relname, p.relname FROM pg_constraint k JOIN pg_class c ON c.oid = k.conrelid "
                 "JOIN pg_class p ON p.oid = k.confrelid WHERE k.contype = 'f'")
    order, left = [], set(todo)
    while left:
        ready = sorted(t for t in left if not any(c == t and p in left and p != t for c, p in deps))
        if not ready:
            sys.exit("Circular foreign keys between: " + ", ".join(sorted(left)))
        order += ready
        left -= set(ready)

    serial = {(t, c) for t, c in query("SELECT table_name, column_name FROM information_schema.columns "
              "WHERE table_schema = 'public' AND column_default LIKE 'nextval(%'")}
    counts = {}
    with tempfile.TemporaryFile("w+", encoding="utf-8", newline="\n") as out:
        out.write("SET client_encoding = 'UTF8';\nBEGIN;\nTRUNCATE " + ", ".join(map(ident, pg)) + ";\n")
        for t in order:
            cols = todo[t]
            names = ", ".join(map(ident, cols))
            out.write(f"COPY {ident(t)} ({names}) FROM STDIN;\n")
            counts[t] = 0
            for row in src.execute(f"SELECT {names} FROM {ident(t)}"):
                out.write("\t".join(convert(v, pg[t][c], f"{t}.{c}") for v, c in zip(row, cols)) + "\n")
                counts[t] += 1
            out.write("\\.\n")
            out.write(f"DO $$ BEGIN IF (SELECT count(*) FROM {ident(t)}) <> {counts[t]} THEN "
                      f"RAISE EXCEPTION 'row count mismatch in {t}'; END IF; END $$;\n")
            for c in cols:
                if (t, c) in serial:
                    out.write(f"DO $$ BEGIN PERFORM setval(pg_get_serial_sequence('{ident(t)}', '{c}'), "
                              f"(SELECT coalesce(max({ident(c)}), 0) + 1 FROM {ident(t)}), false); END $$;\n")
        out.write("COMMIT;\nANALYZE " + ", ".join(map(ident, order)) + ";\n")
        out.flush()
        out.seek(0)
        if subprocess.run(PSQL, stdin=out).returncode:
            sys.exit("Import FAILED - rolled back, PostgreSQL is unchanged.")
    for t in order:
        print(f"{counts[t]:>10}  {t}")
    print("Done. Row counts verified for every table.")


if __name__ == '__main__':
    main()
