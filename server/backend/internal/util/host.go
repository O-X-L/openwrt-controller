package util

import "net"

// HostOnly strips the port from a "host:port" address (http.Request.RemoteAddr,
// net.Conn.RemoteAddr().String(), mochi-mqtt's Client.Net.Remote) for logging - the
// port is an ephemeral per-connection detail with no value for tracing a request back
// to a device/admin, only adding noise to a log pipeline aggregating by source IP.
// Falls back to the original string if it isn't a valid "host:port" pair.
func HostOnly(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	return host
}
