package firewall

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
)

// Policy defines the outbound download and safety rules for NRM.
type Policy struct {
	AllowHTTP         bool
	AllowPrivateHosts bool
	AllowedHosts      []string // optional exact or suffix allowlist (e.g. "github.com")
	BlockedHosts      []string // optional denylist
}

// Default returns the standard security policy for NRM downloads.
// Environment overrides:
//   - NRM_ALLOW_INSECURE=1       allows plain http:// URLs
//   - NRM_ALLOW_PRIVATE_HOSTS=1  allows loopback/RFC1918/link-local hosts
//   - NRM_FIREWALL_ALLOW=a,b     restricts downloads to comma-separated hosts
//   - NRM_FIREWALL_BLOCK=a,b     blocks comma-separated hosts
func Default() *Policy {
	return &Policy{
		AllowHTTP:         os.Getenv("NRM_ALLOW_INSECURE") == "1",
		AllowPrivateHosts: os.Getenv("NRM_ALLOW_PRIVATE_HOSTS") == "1",
		AllowedHosts:      splitCSV(os.Getenv("NRM_FIREWALL_ALLOW")),
		BlockedHosts:      splitCSV(os.Getenv("NRM_FIREWALL_BLOCK")),
	}
}

// Permissive disables scheme and private-host restrictions (intended for local tests).
func Permissive() *Policy {
	return &Policy{
		AllowHTTP:         true,
		AllowPrivateHosts: true,
	}
}

// CheckURL validates whether an outbound download URL complies with the firewall policy.
func (p *Policy) CheckURL(rawURL string) error {
	if p == nil {
		return nil
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("firewall: invalid URL %q: %w", rawURL, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" {
		if !(scheme == "http" && p.AllowHTTP) {
			return fmt.Errorf("firewall: blocked scheme %q in %s (only https:// is allowed; set NRM_ALLOW_INSECURE=1 to override)", scheme, rawURL)
		}
	}

	host := strings.ToLower(u.Hostname())
	if host == "" {
		return fmt.Errorf("firewall: missing host in URL %q", rawURL)
	}

	for _, blocked := range p.BlockedHosts {
		if matchHost(host, blocked) {
			return fmt.Errorf("firewall: host %q is blocked by policy", host)
		}
	}

	if len(p.AllowedHosts) > 0 {
		ok := false
		for _, allowed := range p.AllowedHosts {
			if matchHost(host, allowed) {
				ok = true
				break
			}
		}
		if !ok {
			return fmt.Errorf("firewall: host %q is not in allowlist (%s)", host, strings.Join(p.AllowedHosts, ", "))
		}
	}

	if !p.AllowPrivateHosts {
		if host == "localhost" {
			return fmt.Errorf("firewall: blocked loopback host %q (set NRM_ALLOW_PRIVATE_HOSTS=1 to override)", host)
		}
		if ip := net.ParseIP(host); ip != nil {
			if isPrivateOrSpecialIP(ip) {
				return fmt.Errorf("firewall: blocked private/special IP %q (set NRM_ALLOW_PRIVATE_HOSTS=1 to override)", host)
			}
		}
	}

	return nil
}

// Summary returns a human-readable list of active firewall rules.
func (p *Policy) Summary() []string {
	if p == nil {
		return []string{"policy: disabled"}
	}
	schemeRule := "https only"
	if p.AllowHTTP {
		schemeRule = "https + http (NRM_ALLOW_INSECURE=1)"
	}
	hostRule := "block loopback/private IPs"
	if p.AllowPrivateHosts {
		hostRule = "allow private hosts (NRM_ALLOW_PRIVATE_HOSTS=1)"
	}
	lines := []string{
		"schemes: " + schemeRule,
		"network: " + hostRule,
	}
	if len(p.AllowedHosts) > 0 {
		lines = append(lines, "allowlist: "+strings.Join(p.AllowedHosts, ", "))
	}
	if len(p.BlockedHosts) > 0 {
		lines = append(lines, "denylist: "+strings.Join(p.BlockedHosts, ", "))
	}
	return lines
}

func isPrivateOrSpecialIP(ip net.IP) bool {
	return ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified()
}

func matchHost(host, pattern string) bool {
	pattern = strings.ToLower(strings.TrimSpace(pattern))
	if pattern == "" {
		return false
	}
	return host == pattern || strings.HasSuffix(host, "."+pattern)
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		p := strings.TrimSpace(part)
		if p != "" {
			out = append(out, strings.ToLower(p))
		}
	}
	return out
}
