package api

import (
	"fmt"
	"net"
	"net/url"
)

// ValidateBaseURL requires HTTPS, except for HTTP on loopback development servers.
func ValidateBaseURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return fmt.Errorf("%q is not a valid API URL", raw)
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		ip := net.ParseIP(u.Hostname())
		if u.Hostname() == "localhost" || ip != nil && ip.IsLoopback() {
			return nil
		}
	}
	return fmt.Errorf("API URL must use HTTPS (HTTP is allowed only for loopback development servers)")
}
