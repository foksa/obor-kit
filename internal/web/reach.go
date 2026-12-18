package web

// Other devices' way into obor web: one function answers whether a `tailscale serve` or Funnel rule lets other
// devices open this obor web, at which addresses, and if not, why. It reads `tailscale status --json` and
// `tailscale serve status --json` and never changes Tailscale's configuration or starts Tailscale. The answer is
// cached for a short time and each read has a timeout, so a missing or hanging tailscale delays neither a page nor
// obor web's start.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"obor/internal/project"
)

// ReachState is the state Reach answers with. Tailscale's own state is read first (CouldNotAsk, SignedOut, Starting,
// Stopped, NotInstalled), then the rules: Funnel before serve, and a rule that leads to obor web before one that
// leads elsewhere.
type ReachState string

// The states Reach answers with, as docs/ui/plugins.md "Other devices" reads them.
const (
	ReachFunnel       ReachState = "funnel"        // a Funnel rule forwards to obor web
	ReachServe        ReachState = "serve"         // a serve rule forwards to obor web, Tailscale runs
	ReachOtherPort    ReachState = "other-port"    // a rule forwards to another port
	ReachNoRule       ReachState = "no-rule"       // no rule forwards to obor web
	ReachStopped      ReachState = "stopped"       // Tailscale is stopped (Addresses non-empty: a rule is there)
	ReachStarting     ReachState = "starting"      // Tailscale is starting
	ReachSignedOut    ReachState = "signed-out"    // signed out, or the machine waits for approval
	ReachNotInstalled ReachState = "not-installed" // no tailscale CLI on PATH or Tailscale's Mac app
	ReachCouldNotAsk  ReachState = "could-not-ask" // Tailscale's state or rules could not be read
)

// The kinds of a rule that leads to obor web.
const (
	ReachKindServe  = "serve"
	ReachKindFunnel = "funnel"
)

// ReachAddress is one serve or Funnel rule that leads to obor web's root: its address (without a closing slash; a
// rule mounted on a path keeps the path), its kind (serve or funnel) and the command that turns that rule off.
type ReachAddress struct {
	Address string `json:"address"`
	Kind    string `json:"kind"`
	Off     string `json:"off"`
}

// Reach is GET /api/reach: the state and reason, the rules that lead to obor web (each with its kind and off
// command, primary first), the command that turns a rule on, the machine's Tailscale DNS name, and the other port and
// address when a rule leads elsewhere. Addresses is empty when no known rule reaches obor web; it stays at the last
// known rules when Tailscale cannot be asked (OBOR_WEB_URL's rule, not whether Tailscale runs at that moment).
type Reach struct {
	State        ReachState     `json:"state"`
	Reason       string         `json:"reason"`
	Name         string         `json:"name,omitempty"`
	Addresses    []ReachAddress `json:"addresses"`
	On           string         `json:"on"`
	OtherPort    int            `json:"other_port,omitempty"`
	OtherAddress string         `json:"other_address,omitempty"`
}

// tailscaleCacheFor is how long TailscaleReach keeps its answer before reading the CLI again; a test shortens it.
var tailscaleCacheFor = 5 * time.Second

// tailscaleNow is the cache's clock; a test replaces it.
var tailscaleNow = time.Now

// tailscaleCached is TailscaleReach's last answer, keyed by the port it was read for; the last known rules stay
// here when a later read cannot ask Tailscale.
var tailscaleCached struct {
	mu    sync.Mutex
	at    time.Time
	port  int
	known bool
	ans   Reach
}

// reachAPI is GET /api/reach: the state, reason, addresses and commands for the page.
func (s *Server) reachAPI(w http.ResponseWriter, r *http.Request) {
	read := s.Reach
	if read == nil {
		read = TailscaleReach
	}
	ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
	defer cancel()
	writeJSON(w, http.StatusOK, read(ctx, s.listenPort()))
}

// listenPort is the local TCP port obor web listens on: Server.Listen's port (DefaultPort when Listen is empty).
func (s *Server) listenPort() int {
	addr := s.Listen
	if addr == "" {
		addr = DefaultListen
	}
	if _, p, err := net.SplitHostPort(addr); err == nil {
		if n, err := strconv.Atoi(p); err == nil && n > 0 {
			return n
		}
	}
	return DefaultPort
}

// ruleOrigin is whether origin is the https origin of a rule that leads to this obor web (Reach.Addresses): a page
// opened through a rule on another https port reads and may save, and another port is refused. Only the ports of
// rules that lead to this obor web are accepted.
func (s *Server) ruleOrigin(ctx context.Context, origin string) bool {
	name := s.Tailscale()
	if name == "" {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || strings.ToLower(u.Scheme) != "https" || u.Port() == "" || !strings.EqualFold(u.Hostname(), name) {
		return false
	}
	read := s.Reach
	if read == nil {
		read = TailscaleReach
	}
	r := read(ctx, s.listenPort())
	wantPort := canonicalPort(u.Port())
	for _, a := range r.Addresses {
		au, err := url.Parse(a.Address)
		if err != nil || strings.ToLower(au.Scheme) != "https" {
			continue
		}
		if strings.EqualFold(au.Hostname(), u.Hostname()) && canonicalPort(au.Port()) == wantPort {
			return true
		}
	}
	return false
}

// canonicalPort is a URL's port, 443 when empty.
func canonicalPort(port string) string {
	if port == "" {
		return "443"
	}
	return port
}

// tailscaleCmd is one bounded run of the tailscale CLI: its stdout, or the error. A test supplies a fake.
type tailscaleCmd func(ctx context.Context, path string, args ...string) ([]byte, error)

// TailscaleReach answers whether other devices can open this obor web at local port: its state, reason, the rules
// that lead to obor web (each with its kind and off command), the command that turns one on, and the other port when
// a rule leads elsewhere. port is obor web's local TCP port (0: DefaultPort). It reads `tailscale status --json` and
// `tailscale serve status --json` (the CLI on PATH, else Tailscale's Mac app) within one tailscaleWait, and caches
// the answer for tailscaleCacheFor. It only reads: Tailscale's configuration is never changed, nor is Tailscale
// started. When Tailscale cannot be asked, the last known rules stay.
func TailscaleReach(ctx context.Context, port int) Reach {
	if port <= 0 {
		port = DefaultPort
	}
	now := tailscaleNow()
	tailscaleCached.mu.Lock()
	if tailscaleCached.known && tailscaleCached.port == port && now.Before(tailscaleCached.at.Add(tailscaleCacheFor)) {
		ans := tailscaleCached.ans
		tailscaleCached.mu.Unlock()
		return ans
	}
	tailscaleCached.mu.Unlock()
	bin, err := tailscaleFind()
	var ans Reach
	rulesKnown := false
	if err != nil {
		ans = Reach{State: ReachNotInstalled, Reason: "obor finds no Tailscale on this machine: " + err.Error(),
			Addresses: []ReachAddress{}}
	} else {
		ans, rulesKnown = tailscaleReach(ctx, port, bin, tailscaleExec)
	}
	if ctx.Err() != nil { // the caller's own cancel or deadline: never poison the shared cache
		return ans
	}
	tailscaleCached.mu.Lock()
	if tailscaleCached.known && tailscaleCached.port == port && !rulesKnown {
		prev := tailscaleCached.ans
		if ans.Name == "" {
			ans.Name = prev.Name
		}
		ans.Addresses, ans.OtherPort, ans.OtherAddress = prev.Addresses, prev.OtherPort, prev.OtherAddress
	}
	tailscaleCached.known, tailscaleCached.at, tailscaleCached.port, tailscaleCached.ans = true, tailscaleNow(), port, ans
	tailscaleCached.mu.Unlock()
	return ans
}

// tailscaleServe is the part of `tailscale serve status --json` obor web reads: the port handlers, the web rules and
// which host:port pairs Funnel allows, plus any foreground rules (session id -> the same shape). Fields obor does not
// know are ignored.
type tailscaleServe struct {
	TCP         map[string]tailscaleTCP `json:"TCP"`
	Web         map[string]tailscaleWeb `json:"Web"`
	AllowFunnel map[string]bool         `json:"AllowFunnel"`
	Foreground  map[string]serveConfig  `json:"Foreground"`
}

type serveConfig struct {
	TCP         map[string]tailscaleTCP `json:"TCP"`
	Web         map[string]tailscaleWeb `json:"Web"`
	AllowFunnel map[string]bool         `json:"AllowFunnel"`
}

// serveConfigs are the background config, then each foreground config in sorted session id order.
func (sv tailscaleServe) serveConfigs() []serveConfig {
	out := []serveConfig{{TCP: sv.TCP, Web: sv.Web, AllowFunnel: sv.AllowFunnel}}
	for _, id := range slices.Sorted(maps.Keys(sv.Foreground)) {
		out = append(out, sv.Foreground[id])
	}
	return out
}

type tailscaleTCP struct {
	HTTPS bool `json:"HTTPS"`
	HTTP  bool `json:"HTTP"`
}

type tailscaleWeb struct {
	Handlers map[string]tailscaleHandler `json:"Handlers"`
}

type tailscaleHandler struct {
	Proxy string `json:"Proxy"`
}

// tailscaleReach is TailscaleReach's read: status, then serve rules, both within tailscaleWait and both through run.
// rulesKnown is false when the rules could not be read, so the caller keeps the last known rules.
func tailscaleReach(ctx context.Context, port int, bin tailscaleBin, run tailscaleCmd) (Reach, bool) {
	ctx, cancel := context.WithTimeout(ctx, tailscaleWait)
	defer cancel()
	on := ""
	if bin.word != "" {
		on = bin.word + " serve --bg " + strconv.Itoa(port)
	}
	out, err := run(ctx, bin.path, "status", "--json")
	if err != nil {
		return Reach{State: ReachCouldNotAsk, Addresses: []ReachAddress{}, On: on,
			Reason: "could not ask Tailscale: " + tailscaleCmdErr(ctx, "tailscale status --json", err)}, false
	}
	var st tailscaleStatus
	if err := json.Unmarshal(out, &st); err != nil {
		return Reach{State: ReachCouldNotAsk, Addresses: []ReachAddress{}, On: on,
			Reason: "could not ask Tailscale: tailscale status --json: " + err.Error()}, false
	}
	switch st.BackendState {
	case "Running", "Stopped", "Starting", "NoState", "NeedsLogin", "NeedsMachineAuth":
	default:
		return Reach{State: ReachCouldNotAsk, Addresses: []ReachAddress{}, On: on,
			Reason: fmt.Sprintf("could not ask Tailscale: BackendState %q is not one obor knows", st.BackendState)}, false
	}
	name := strings.ToLower(strings.TrimSuffix(st.Self.DNSName, "."))
	serveOut, serr := run(ctx, bin.path, "serve", "status", "--json")
	rulesKnown := false
	var addresses []ReachAddress
	var otherPort int
	var otherAddress string
	serveProblem := ""
	if serr != nil {
		serveProblem = tailscaleCmdErr(ctx, "tailscale serve status --json", serr)
	} else {
		if len(strings.TrimSpace(string(serveOut))) == 0 {
			serveOut = []byte("{}")
		}
		var sv tailscaleServe
		if err := json.Unmarshal(serveOut, &sv); err != nil {
			serveProblem = "tailscale serve status --json: " + err.Error()
		} else {
			rulesKnown = true
			addresses, otherPort, otherAddress = tailscaleRules(sv, name, port, bin.word)
		}
	}
	if addresses == nil {
		addresses = []ReachAddress{}
	}
	r := Reach{Name: name, Addresses: addresses, On: on, OtherPort: otherPort, OtherAddress: otherAddress}
	switch st.BackendState {
	case "Running":
		switch {
		case serr != nil || serveProblem != "":
			r.State = ReachCouldNotAsk
			r.Reason = "could not ask Tailscale: " + serveProblem
		case hasKind(addresses, ReachKindFunnel):
			r.State = ReachFunnel
			r.Reason = "a Tailscale Funnel rule forwards to obor web: anyone on the internet can open it"
		case len(addresses) > 0:
			r.State = ReachServe
		case otherPort > 0:
			r.State = ReachOtherPort
			r.Reason = fmt.Sprintf("a rule forwards %s to port %d, not obor web's port %d", otherAddress, otherPort, port)
		default:
			r.State = ReachNoRule
			r.Reason = fmt.Sprintf("Only this machine can open obor web: no tailscale serve rule forwards to 127.0.0.1:%d", port)
		}
	case "Stopped":
		r.State = ReachStopped
		switch {
		case hasKind(addresses, ReachKindFunnel):
			r.Reason = "Tailscale is stopped; starting it opens obor web to the whole internet"
		case len(addresses) > 0:
			r.Reason = "Tailscale is stopped; the address works again once it runs"
		default:
			r.Reason = "Tailscale is stopped: Start Tailscale first"
		}
	case "Starting", "NoState":
		r.State = ReachStarting
		r.Reason = "Tailscale is starting; the rules show here in a moment"
	case "NeedsLogin":
		r.State = ReachSignedOut
		r.Reason = "Tailscale is signed out; run " + bin.word + " up to sign in"
	case "NeedsMachineAuth":
		r.State = ReachSignedOut
		r.Reason = "Tailscale waits for machine approval; approve this machine in the Tailscale admin console"
	}
	return r, rulesKnown
}

// tailscaleCmdErr words a failed or timed-out tailscale command.
func tailscaleCmdErr(ctx context.Context, what string, err error) string {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return what + ": timed out"
	case errors.Is(ctx.Err(), context.Canceled):
		return what + ": canceled"
	}
	return what + ": " + tailscaleErrText(err)
}

// tailscaleRules reads serve's rules, background then foreground: every handler that proxies to obor web's root (on
// any mounted path, whose mount Tailscale strips before proxying) is a rule leading to obor web, with its kind and
// off command (empty for a foreground rule, which has no off command); a proxy to another port is the "other port"
// (its address too). Addresses are primary first: https before http, root mount before a path, port 443 first, then
// numeric port. Only rules for this machine's name count when the name is known.
func tailscaleRules(sv tailscaleServe, name string, port int, word string) (addresses []ReachAddress, otherPort int, otherAddress string) {
	type candidate struct {
		ReachAddress
		scheme      string
		root        bool
		servePort   int
		host, mount string
	}
	var rules []candidate
	otherPort, otherAddress = 0, ""
	for ci, cfg := range sv.serveConfigs() {
		foreground := ci > 0
		for _, hp := range slices.Sorted(maps.Keys(cfg.Web)) {
			rule := cfg.Web[hp]
			host, servePort, err := net.SplitHostPort(hp)
			if err != nil || host == "" || servePort == "" {
				continue
			}
			host = strings.ToLower(strings.TrimSuffix(host, "."))
			if name != "" && host != name {
				continue
			}
			portNum, _ := strconv.Atoi(servePort)
			scheme := "https"
			if h, ok := cfg.TCP[servePort]; ok && h.HTTP && !h.HTTPS {
				scheme = "http"
			}
			for _, mount := range slices.Sorted(maps.Keys(rule.Handlers)) {
				h := rule.Handlers[mount]
				targetPort, root := proxyTarget(h.Proxy)
				addr := ruleAddress(host, servePort, mount, cfg.TCP)
				if targetPort == port && root && addr != "" {
					kind := ReachKindServe
					if sv.AllowFunnel[hp] || cfg.AllowFunnel[hp] {
						kind = ReachKindFunnel
					}
					off := ""
					if !foreground {
						off = offCommand(word, kind, servePort, mount, cfg.TCP)
					}
					rules = append(rules, candidate{
						ReachAddress: ReachAddress{Address: addr, Kind: kind, Off: off},
						scheme:       scheme, root: mountPath(mount) == "", servePort: portNum, host: host, mount: mount,
					})
					continue
				}
				if targetPort > 0 && targetPort != port && otherPort == 0 {
					otherPort, otherAddress = targetPort, addr
				}
			}
		}
	}
	slices.SortFunc(rules, func(a, b candidate) int {
		if a.scheme != b.scheme {
			if a.scheme == "https" {
				return -1
			}
			if b.scheme == "https" {
				return 1
			}
			return strings.Compare(a.scheme, b.scheme)
		}
		if a.root != b.root {
			if a.root {
				return -1
			}
			return 1
		}
		if a.servePort == 443 && b.servePort != 443 {
			return -1
		}
		if b.servePort == 443 && a.servePort != 443 {
			return 1
		}
		if a.servePort != b.servePort {
			if a.servePort < b.servePort {
				return -1
			}
			return 1
		}
		if c := strings.Compare(a.host, b.host); c != 0 {
			return c
		}
		if c := strings.Compare(a.mount, b.mount); c != 0 {
			return c
		}
		return strings.Compare(a.Address, b.Address)
	})
	addresses = make([]ReachAddress, 0, len(rules))
	for _, r := range rules {
		addresses = append(addresses, r.ReachAddress)
	}
	return addresses, otherPort, otherAddress
}

// hasKind is whether any address is of kind.
func hasKind(addresses []ReachAddress, kind string) bool {
	return slices.ContainsFunc(addresses, func(a ReachAddress) bool { return a.Kind == kind })
}

// proxyTarget is the local port a serve handler's Proxy forwards to, and whether it forwards to its root (no path
// beyond "/"). A handler that is not an HTTP proxy has port 0.
func proxyTarget(proxy string) (port int, root bool) {
	raw := strings.TrimSpace(proxy)
	if raw == "" {
		return 0, false
	}
	if n, err := strconv.Atoi(raw); err == nil && n > 0 {
		return n, true
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return 0, false
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "http", "https", "https+insecure", "https-insecure":
	default:
		return 0, false
	}
	p := u.Port()
	if p == "" {
		if scheme == "http" {
			p = "80"
		} else {
			p = "443"
		}
	}
	n, err := strconv.Atoi(p)
	if err != nil || n <= 0 {
		return 0, false
	}
	host := strings.ToLower(u.Hostname())
	local := host == "127.0.0.1" || host == "localhost" || host == "::1"
	return n, local && (u.Path == "" || u.Path == "/")
}

// ruleAddress is a serve rule's address: its https (or http, when the port's TCP handler says so) origin, without
// the default port (443 or 80), plus the rule's mount path when it is not "/", without a closing slash.
func ruleAddress(host, servePort, mount string, tcp map[string]tailscaleTCP) string {
	if host == "" || servePort == "" {
		return ""
	}
	scheme := "https"
	if h, ok := tcp[servePort]; ok && h.HTTP && !h.HTTPS {
		scheme = "http"
	}
	var origin string
	if scheme == "https" && servePort == "443" || scheme == "http" && servePort == "80" {
		if strings.Contains(host, ":") {
			origin = scheme + "://[" + strings.Trim(host, "[]") + "]"
		} else {
			origin = scheme + "://" + host
		}
	} else {
		origin = scheme + "://" + net.JoinHostPort(host, servePort)
	}
	if path := mountPath(mount); path != "" {
		return origin + path
	}
	return origin
}

// mountPath is a rule's mounted path as its address writes it: "" for "/", else with a leading slash and no trailing
// slash.
func mountPath(mount string) string {
	m := strings.TrimRight(mount, "/")
	if m == "" {
		return ""
	}
	if !strings.HasPrefix(m, "/") {
		m = "/" + m
	}
	return m
}

// offCommand is the shell command that turns off one rule: the CLI as obor found it, serve or funnel, the rule's
// port's https (or http) flag, its path when it is not the root, then off.
func offCommand(word, kind, servePort, mount string, tcp map[string]tailscaleTCP) string {
	flag := "--https=" + servePort
	if h, ok := tcp[servePort]; ok && h.HTTP && !h.HTTPS {
		flag = "--http=" + servePort
	}
	cmd := "serve"
	if kind == ReachKindFunnel {
		cmd = "funnel"
	}
	parts := []string{word, cmd, flag}
	if path := mountPath(mount); path != "" {
		parts = append(parts, project.ShellQuote("--set-path="+path))
	}
	parts = append(parts, "off")
	return strings.Join(parts, " ")
}
