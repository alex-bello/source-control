package providers

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// ValidateProviderHost rejects ambiguous host values and cleartext remote API
// endpoints. HTTP is limited to explicit loopback development hosts.
func ValidateProviderHost(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u == nil || u.Opaque != "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Hostname() == "" {
		return fmt.Errorf("provider host must be an absolute HTTP(S) URL with no credentials, path, query, or fragment")
	}
	if u.Path != "" && u.Path != "/" {
		return fmt.Errorf("provider host must not include a path")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("provider host has an invalid port")
		}
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return fmt.Errorf("provider host must use HTTPS")
	}
	if u.Scheme == "http" && !isLoopbackHost(u.Hostname()) {
		return fmt.Errorf("HTTP provider hosts are allowed only on loopback")
	}
	return nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Provider errors are normalized without echoing request objects or tokens.
func safeError(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("provider request failed")
}
