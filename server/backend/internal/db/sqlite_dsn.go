package db

// SQLiteDSN is the connection string for the SQLite backend. Every pooled
// connection gets these pragmas:
//
//   - foreign_keys(1): SQLite has FK enforcement off by default per
//     connection, unlike Postgres.
//   - busy_timeout(5000): a writer waits for the lock instead of failing at
//     once with SQLITE_BUSY - the MQTT handlers, the scheduler and the
//     cleanup jobs all write concurrently.
//   - journal_mode(WAL): readers never block the writer (and vice versa).
//   - _txlock=immediate: a transaction takes the write lock when it
//     begins. A transaction that reads first and writes later would
//     otherwise fail with SQLITE_BUSY right at the upgrade, which the busy
//     timeout cannot help with.
//
// Exported so cmd/admin-password-reset can open the same database the
// running controller holds, with the same locking/WAL settings.
func SQLiteDSN(path string) string {
	return path + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_txlock=immediate"
}
