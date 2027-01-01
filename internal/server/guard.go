package server

import (
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
)

// contentSecurityPolicy lets the page load its own files only.
const contentSecurityPolicy = "default-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

// self knows the names under which this server may be addressed.
type self struct {
	hosts   map[string]bool
	port    string
	outside string // another port that leads here, such as that of a container; empty for none
	all     bool   // listens on every address of the machine
}

func newSelf(listen string, addr *net.TCPAddr) self {
	s := self{
		hosts: map[string]bool{"localhost": true, normalHost(addr.IP.String()): true},
		port:  strconv.Itoa(addr.Port),
		all:   addr.IP.IsUnspecified(),
	}
	if host, _, err := net.SplitHostPort(listen); err == nil && host != "" {
		s.hosts[normalHost(host)] = true
	}
	return s
}

// guard keeps other websites out. The check of Host stops a foreign name that
// points to this machine, the check of Origin stops writing from a foreign page.
func (s self) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.is(r, r.Host) {
			writeError(w, http.StatusForbidden, "Open Ideamill at the address that it printed at the start.")
			return
		}
		if writes(r.Method) {
			for _, origin := range r.Header.Values("Origin") {
				host, ok := strings.CutPrefix(origin, "http://")
				if !ok || !s.is(r, host) {
					writeError(w, http.StatusForbidden, "Send this request from the page of Ideamill, not from another website.")
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// is reports whether hostport, from a header of r, means this server.
func (s self) is(r *http.Request, hostport string) bool {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		host, port = strings.Trim(hostport, "[]"), "80"
	}
	host = normalHost(host)
	// An address such as "localhost:" has an empty port, which must not match an empty setting.
	if port != s.port && (s.outside == "" || port != s.outside) {
		return false
	}
	if s.hosts[host] {
		return true
	}
	if !s.all {
		return false
	}
	// The address on which this connection arrived is a listen address too.
	local, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	return ok && normalHost(local.IP.String()) == host
}

func writes(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return true
}

// normalHost gives each spelling of a name or an IP address the same text.
func normalHost(host string) string {
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Unmap().String()
	}
	return strings.ToLower(host)
}
