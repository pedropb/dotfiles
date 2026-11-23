// The Tailscale daemon forwards raw TLS and a PROXY v2 peer address over loopback.
package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type config struct {
	Domain   string
	Projects map[string]string
}

type identity struct {
	Node struct {
		StableID  string
		Name      string
		Sharer    int64
		User      int64
		Tags      []string
		Addresses []netip.Prefix
	}
	UserProfile struct {
		ID        int64
		LoginName string
	}
}

func whois(ctx context.Context, addr netip.Addr) (identity, error) {
	var id identity
	if !netip.MustParsePrefix("100.64.0.0/10").Contains(addr) {
		return id, errors.New("not a tailnet address")
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "tailscale", "whois", "--json", addr.String()).Output()
	if err != nil {
		return id, err
	}
	if err = json.Unmarshal(out, &id); err != nil {
		return id, err
	}
	if id.Node.StableID != "" && id.Node.Sharer == 0 {
		for _, prefix := range id.Node.Addresses {
			if prefix.Addr() == addr && prefix.IsSingleIP() {
				return id, nil
			}
		}
	}
	return id, errors.New("unverified tailnet node address")
}

const clientTag = "tag:ultimate-client"

func principal(peer, self identity) string {
	// WhoIs exposes the control-plane MagicDNS name on peers, not StableTailnetID.
	_, localNet, _ := strings.Cut(self.Node.Name, ".")
	_, peerNet, _ := strings.Cut(peer.Node.Name, ".")
	if localNet == "" || peerNet != localNet || peer.Node.Sharer != 0 {
		return ""
	}
	if slices.Contains(peer.Node.Tags, clientTag) {
		return clientTag
	}
	if peer.Node.StableID == self.Node.StableID && peer.Node.User != 0 &&
		peer.Node.User == self.Node.User && peer.UserProfile.ID == peer.Node.User && len(peer.Node.Tags) == 0 {
		return peer.UserProfile.LoginName
	}
	return ""
}

// Share an in-flight identity lookup across concurrent HTTP/2 asset requests.
// Nothing is cached after it finishes: the next request observes tag revocation.
type lookup struct {
	done  chan struct{}
	login string
}

func verifier(self identity) func(context.Context, netip.Addr) string {
	var mu sync.Mutex
	inflight := make(map[netip.Addr]*lookup)
	return func(ctx context.Context, ip netip.Addr) string {
		mu.Lock()
		if pending := inflight[ip]; pending != nil {
			mu.Unlock()
			select {
			case <-pending.done:
				return pending.login
			case <-ctx.Done():
				return ""
			}
		}
		pending := &lookup{done: make(chan struct{})}
		inflight[ip] = pending
		mu.Unlock()
		if peer, err := whois(context.WithoutCancel(ctx), ip); err == nil {
			pending.login = principal(peer, self)
		}
		mu.Lock()
		delete(inflight, ip)
		close(pending.done)
		mu.Unlock()
		return pending.login
	}
}

func route(home, root string) (int, string, bool) {
	hash := sha256.Sum256([]byte(root))
	dir := filepath.Join(home, ".ultimate/projects", fmt.Sprintf("%s-%x", filepath.Base(root), hash[:4]))
	var lock struct {
		PID, Port int
		Project   string
	}
	var reg struct {
		PID, Port int
		Token     string
	}
	data, err := os.ReadFile(filepath.Join(dir, "ultimate.lock"))
	if err != nil || json.Unmarshal(data, &lock) != nil || lock.Project != root || lock.PID <= 0 || syscall.Kill(lock.PID, 0) != nil {
		return 0, "", false
	}
	f, err := os.Open(filepath.Join(dir, "gateway.json"))
	if err != nil {
		return 0, "", false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || json.NewDecoder(f).Decode(&reg) != nil || reg.PID <= 0 || syscall.Kill(reg.PID, 0) != nil || reg.Port < 1 || reg.Port > 65535 || reg.Port != lock.Port {
		return 0, "", false
	}
	if token, err := hex.DecodeString(reg.Token); err != nil || len(token) != 32 {
		return 0, "", false
	}
	return reg.Port, reg.Token, true
}

type relayListener struct {
	net.Listener
	self netip.Addr
}

type peerConn struct {
	net.Conn
	peer *net.TCPAddr
}

func (c peerConn) RemoteAddr() net.Addr { return c.peer }

func (l relayListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		// Serve writes this fixed IPv4/TCP frame before copying any client bytes.
		// No TLS, HTTP headers or fallback address can substitute for the frame.
		var frame [28]byte
		c.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, err = io.ReadFull(c, frame[:])
		if err == nil && string(frame[:16]) == "\r\n\r\n\x00\r\nQUIT\n\x21\x11\x00\x0c" &&
			netip.AddrFrom4([4]byte(frame[20:24])) == l.self {
			c.SetReadDeadline(time.Time{})
			return peerConn{c, &net.TCPAddr{IP: net.IP(frame[16:20]), Port: int(binary.BigEndian.Uint16(frame[24:26]))}}, nil
		}
		c.Close()
	}
}

func run() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	var cfg config
	if len(os.Args) != 2 {
		return errors.New("pass the gateway configuration file")
	}
	data, err := os.ReadFile(os.Args[1])
	if err != nil {
		return err
	}
	if err = json.Unmarshal(data, &cfg); err != nil {
		return err
	}
	if cfg.Domain == "" || filepath.Base(cfg.Domain) != cfg.Domain || cfg.Projects[cfg.Domain] == "" {
		return errors.New("invalid gateway domain or missing default project")
	}
	for host, root := range cfg.Projects {
		label, nested := strings.CutSuffix(host, "."+cfg.Domain)
		if (host != cfg.Domain && (!nested || label == "" || strings.Contains(label, "."))) || !filepath.IsAbs(root) || filepath.Clean(root) != root {
			return fmt.Errorf("invalid project mapping: %q", host)
		}
	}
	output, err := exec.Command("tailscale", "ip", "-4").Output()
	if err != nil {
		return err
	}
	self, err := netip.ParseAddr(strings.TrimSpace(string(output)))
	if err != nil {
		return err
	}
	owner, err := whois(context.Background(), self)
	if err != nil {
		return err
	}
	verify := verifier(owner)
	ln, err := net.Listen("tcp4", "127.0.0.1:18443")
	if err != nil {
		return err
	}
	defer ln.Close()
	cert := filepath.Join(home, ".local/state/ultimate-acme/certificates", cfg.Domain)
	srv := http.Server{ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
		if _, ok := cfg.Projects[hello.ServerName]; !ok {
			return nil, errors.New("unknown gateway name")
		}
		pair, err := tls.LoadX509KeyPair(cert+".crt", cert+".key")
		return &pair, err
	}}}
	srv.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := strings.TrimSuffix(r.Host, ":443")
		root, ok := cfg.Projects[host]
		if !ok || r.TLS.ServerName != host {
			http.Error(w, "Unknown project", 421)
			return
		}
		peer, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil {
			http.Error(w, "Forbidden", 403)
			return
		}
		login := verify(r.Context(), peer.Addr())
		if login == "" {
			http.Error(w, "Forbidden", 403)
			return
		}
		port, token, ok := route(home, root)
		if !ok {
			http.Error(w, "Project is not running", 503)
			return
		}
		proxy := httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
			for key := range p.Out.Header {
				if strings.HasPrefix(strings.ToLower(key), "tailscale-") || strings.HasPrefix(strings.ToLower(key), "x-forwarded-") {
					p.Out.Header.Del(key)
				}
			}
			p.Out.URL.Scheme = "http"
			p.Out.URL.Host = net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
			p.Out.Host = host
			p.SetXForwarded()
			p.Out.Header.Set("X-Ultimate-Gateway", token)
			p.Out.Header.Set("Tailscale-User-Login", login)
		}}
		proxy.ServeHTTP(w, r)
	})
	log.Printf("serving %s on %s", cfg.Domain, ln.Addr())
	return srv.ServeTLS(relayListener{ln, self}, "", "")
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
