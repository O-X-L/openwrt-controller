package util

import "net"

// HostOnly strips the port from a "host:port" address string (as returned
// by http.Request.RemoteAddr, net.Conn.RemoteAddr().String(), or
// mochi-mqtt's Client.Net.Remote) for logging - the port is an ephemeral,
// per-connection detail with no value for tracing a request back to a
// device/admin, and only adds noise to a log pipeline querying/aggregating
// by source IP. Falls back to the original string unchanged if it isn't a
// valid "host:port" pair, rather than dropping the value outright.
func HostOnly(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	return host
}
