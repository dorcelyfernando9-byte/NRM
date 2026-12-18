package firewall

import "testing"

func TestCheckURLDefaultPolicy(t *testing.T) {
	p := &Policy{}
	if err := p.CheckURL("https://go.dev/dl/go1.27.3.linux-amd64.tar.gz"); err != nil {
		t.Fatalf("expected https URL allowed, got %v", err)
	}
	if err := p.CheckURL("http://example.com/tool.tar.gz"); err == nil {
		t.Fatalf("expected http URL blocked by default")
	}
	if err := p.CheckURL("https://127.0.0.1/tool.tar.gz"); err == nil {
		t.Fatalf("expected loopback IP blocked by default")
	}
	if err := p.CheckURL("https://169.254.169.254/latest/meta-data"); err == nil {
		t.Fatalf("expected link-local metadata IP blocked by default")
	}
	if err := p.CheckURL("file:///etc/passwd"); err == nil {
		t.Fatalf("expected file:// scheme blocked")
	}
}

func TestCheckURLAllowAndBlockLists(t *testing.T) {
	p := &Policy{
		AllowedHosts: []string{"github.com", "go.dev"},
		BlockedHosts: []string{"evil.github.com"},
	}
	if err := p.CheckURL("https://api.github.com/repos/a/b"); err != nil {
		t.Fatalf("expected subdomain of github.com allowed, got %v", err)
	}
	if err := p.CheckURL("https://evil.github.com/payload"); err == nil {
		t.Fatalf("expected blocked host rejected")
	}
	if err := p.CheckURL("https://nodejs.org/dist/index.json"); err == nil {
		t.Fatalf("expected non-allowlisted host rejected")
	}
}
