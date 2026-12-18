package web

// Other devices' way into obor web: one function answers whether other devices can open this obor web, directly
// when it listens on the Mac's Tailscale address or through a `tailscale serve` or Funnel rule that forwards to its
// listener address, at which addresses, and if not, why. It reads `tailscale status --json` and
// `tailscale serve status --json` and never changes Tailscale's configuration or starts Tailscale. The answer is
// cached for a short time and each read has a timeout, so a missing or hanging tailscale delays neither a page nor
// obor web's start.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"obor/internal/project"
)

// ReachState is the state Reach answers with. Tailscale's own state is read first (CouldNotAsk, SignedOut, Starting,
// Stopped, NotInstalled); when Tailscale runs, a Funnel rule that leads to this listener is red, a listener on the
// Tailscale address has its own state before the other rules, then serve, other-port and no-rule.
type ReachState string

// The states Reach answers with, as docs/ui/plugins.md "Other devices" reads them.
const (
	ReachFunnel       ReachState = "funnel"        // a Funnel rule forwards to this listener
	ReachListen       ReachState = "listen"        // obor web listens on the Mac's Tailscale address
	ReachServe        ReachState = "serve"         // a serve rule forwards to this listener, Tailscale runs
	ReachOtherPort    ReachState = "other-port"    // a rule forwards elsewhere
	ReachNoRule       ReachState = "no-rule"       // no rule forwards to this listener
	ReachStopped      ReachState = "stopped"       // Tailscale is stopped (Addresses non-empty: a rule or listener is there)
	ReachStarting     ReachState = "starting"      // Tailscale is starting
	ReachSignedOut    ReachState = "signed-out"    // signed out, or the machine waits for approval
	ReachNotInstalled ReachState = "not-installed" // no tailscale CLI on PATH or Tailscale's Mac app
	ReachCouldNotAsk  ReachState = "could-not-ask" // Tailscale's state or rules could not be read
)

// The kinds of a way into obor web: the direct listener on the Mac's Tailscale address, or a serve or Funnel rule.
const (
	ReachKindListen = "listen"
	ReachKindServe  = "serve"
	ReachKindFunnel = "funnel"
)

// ReachAddress is one way into obor web: the direct Tailscale listener or a serve or Funnel rule that leads to it.
// Its address has no closing slash (a rule mounted on a path keeps the path); its kind is listen, serve or funnel,
// and its off command turns a rule off ("" for the direct listener and a rule in a terminal's foreground).
type ReachAddress struct {
	Address string `json:"address"`
	Kind    string `json:"kind"`
	Off     string `json:"off"`
}

// Reach is GET /api/reach: the state in words (Title, and Reason under it), the ways into obor web (each with its kind
// and off command, primary first), the command that turns a rule on, the machine's Tailscale DNS name, and the other
// port and address when a rule leads elsewhere. Addresses is empty when no known way in reaches obor web; it stays at
// the last known ways when Tailscale cannot be asked (OBOR_WEB_URL's addresses, not whether Tailscale runs at that
// moment).
//
// Warning is who has full control with no login: set exactly while a way in is open (ReachListen, ReachServe,
// ReachFunnel). OffNote is what follows the off commands, set with them. OnNote is what the on command gives; "" where
// the Settings page offers no on command. Local is the address this machine itself opens obor web at (the server's,
// not Tailscale's).
type Reach struct {
	State        ReachState     `json:"state"`
	Title        string         `json:"title"`
	Reason       string         `json:"reason"`
	Warning      string         `json:"warning,omitempty"`
	OffNote      string         `json:"off_note,omitempty"`
	OnNote       string         `json:"on_note,omitempty"`
	Local        string         `json:"local,omitempty"`
	Name         string         `json:"name,omitempty"`
	Addresses    []ReachAddress `json:"addresses"`
	On           string         `json:"on"`
	OtherPort    int            `json:"other_port,omitempty"`
	OtherAddress string         `json:"other_address,omitempty"`
	// rulesKnown is whether this read read the rules: false where Addresses is empty or the last known one's.
	rulesKnown bool `json:"-"`
}

// ReachURL is the address at which other devices open r, without a closing slash: its first https rule address at the
// root (atRoot), else the direct http listener address, "" for none. It follows the way in, not whether Tailscale runs.
// With no such address, ok is false when r does not tell: its rules were not read, or Tailscale is starting or signed
// out.
func ReachURL(r Reach) (url string, ok bool) {
	for _, a := range r.Addresses {
		if strings.HasPrefix(a.Address, "https://") && atRoot(a) {
			return strings.TrimSuffix(a.Address, "/"), true
		}
	}
	for _, a := range r.Addresses {
		if a.Kind == ReachKindListen && strings.HasPrefix(a.Address, "http://") {
			return strings.TrimSuffix(a.Address, "/"), true
		}
	}
	return "", r.rulesKnown && r.State != ReachStarting && r.State != ReachSignedOut
}

// atRoot is whether a's address has no path. The page loads its files from the root, so it does not open at an address
// with one.
func atRoot(a ReachAddress) bool {
	u, err := url.Parse(a.Address)
	return err == nil && (u.Path == "" || u.Path == "/")
}

// onlyPaths is whether ways in lead to obor web and none of them is at the root.
func onlyPaths(addresses []ReachAddress) bool {
	return len(addresses) > 0 && !slices.ContainsFunc(addresses, atRoot)
}

// The words of Reach that several states share.
const (
	reachOnlyHere  = "Only this machine can open obor web"
	reachCannot    = "Other devices cannot open obor web"
	reachNotKnown  = "Not known whether other devices can open obor web"
	reachNoLogin   = "There is no login: every device on your tailnet gets full control."
	reachOnTailnet = "Every device on your tailnet can open this page and has full control: it reads every project and " +
		"agent, types to them, and changes settings. So can people you shared this machine with, unless your Tailscale " +
		"access rules stop them."
	reachOnInternet = "Anyone who finds this address has full control: they read every project and agent, type to them, " +
		"and change settings."
	reachNeedsRoot = "obor web's page needs a rule at the root: it does not open at an address with a path."
)

// tailscaleCacheFor is how long TailscaleReach keeps its answer before reading the CLI again; a test shortens it.
var tailscaleCacheFor = 5 * time.Second

// tailscaleNow is the cache's clock; a test replaces it.
var tailscaleNow = time.Now

// tailscaleCached is TailscaleReach's last answer, keyed by the listener address it was read for; the last known ways
// in stay here when a later read cannot ask Tailscale. mu is held while Tailscale is read: callers at the same moment
// wait for one read and share its answer.
var tailscaleCached struct {
	mu     sync.Mutex
	at     time.Time
	listen string
	known  bool
	ans    Reach
}

// reachAPI is GET /api/reach: the state, its words, the addresses and the commands for the page.
func (s *Server) reachAPI(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
	defer cancel()
	writeJSON(w, http.StatusOK, s.reach(ctx))
}

// reach is obor web's one read of Reach: the card, the plugins' address, the internet note and the Host check all learn
// from it. An answer with a name sets the name obor web answers to and, when it is a new one, says its address; an answer
// without one changes nothing. Each answer goes to WatchInternet too, except one its caller gave up on.
func (s *Server) reach(ctx context.Context) Reach {
	read := s.Reach
	if read == nil {
		read = TailscaleReach
	}
	listen := cmp.Or(s.Listen, DefaultListen)
	r := read(ctx, listen)
	r.Local = "http://" + listen + "/"
	if r.Name != "" && s.SetTailscale(r.Name) {
		s.logf("https://%s/ (Tailscale serve; the certificate is Tailscale's)", r.Name)
	}
	if ctx.Err() == nil {
		s.reached.put(r)
	}
	return r
}

// WebURL is ReachURL of a fresh answer: the plugins' OBOR_WEB_URL.
func (s *Server) WebURL(ctx context.Context) (url string, ok bool) { return ReachURL(s.reach(ctx)) }

// reachListen is the address obor web listens on as TailscaleReach reads it: the default listen when listen is "",
// its host and port, whether the host is loopback or a Tailscale IP, and that IP.
type reachListen struct {
	addr     string
	host     string
	port     int
	ip       netip.Addr
	hasIP    bool
	loopback bool
	tailnet  bool
}

// parseReachListen parses a --listen value as the listener TailscaleReach matches rules against.
func parseReachListen(listen string) reachListen {
	if listen == "" {
		listen = DefaultListen
	}
	l := reachListen{addr: listen, port: DefaultPort}
	host, portText, err := net.SplitHostPort(listen)
	if err != nil {
		return l
	}
	l.host = host
	if n, err := strconv.Atoi(portText); err == nil && n > 0 {
		l.port = n
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		l.ip, l.hasIP = ip, true
		l.loopback = ip.IsLoopback()
		l.tailnet = Tailnet(host)
	} else if strings.EqualFold(host, "localhost") {
		l.host = "localhost"
		l.loopback = true
	}
	return l
}

// targetIsHere is whether a proxy handler's target host, port and root path forwards to this listener. A loopback
// listener takes localhost and its own loopback IP (and any loopback IP when it listens on localhost, which can
// resolve to either family); a Tailscale-address listener takes exactly its own IP.
func (l reachListen) targetIsHere(host string, port int, root bool) bool {
	if host == "" || port != l.port || !root {
		return false
	}
	if l.tailnet {
		ip, err := netip.ParseAddr(host)
		return err == nil && ip.Unmap() == l.ip
	}
	if l.loopback {
		if host == "localhost" {
			return true
		}
		ip, err := netip.ParseAddr(host)
		if err != nil || !ip.Unmap().IsLoopback() {
			return false
		}
		return l.host == "localhost" || !l.hasIP || ip.Unmap() == l.ip
	}
	return strings.EqualFold(host, l.host)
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
	r := s.reach(ctx)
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

// TailscaleReach answers whether other devices can open this obor web listening on listen ("" is DefaultListen): its
// state, reason, the ways in that lead to it (each with its kind and off command), the command that turns a rule on,
// and the other port when a rule leads elsewhere. It reads `tailscale status --json` and
// `tailscale serve status --json` (the CLI on PATH, else Tailscale's Mac app) within one tailscaleWait, and caches
// the answer for tailscaleCacheFor; calls at the same moment share one read. It only reads: Tailscale's configuration
// is never changed, nor is Tailscale started. When Tailscale cannot be asked, the last known ways in stay.
func TailscaleReach(ctx context.Context, listen string) Reach {
	l := parseReachListen(listen)
	tailscaleCached.mu.Lock()
	defer tailscaleCached.mu.Unlock()
	if tailscaleCached.known && tailscaleCached.listen == l.addr && tailscaleNow().Before(tailscaleCached.at.Add(tailscaleCacheFor)) {
		return tailscaleCached.ans
	}
	bin, err := tailscaleFind()
	var ans Reach
	rulesKnown := false
	if err != nil {
		ans = notInstalled(err)
	} else {
		ans, rulesKnown = tailscaleReach(ctx, l.addr, bin, tailscaleExec)
	}
	if ctx.Err() != nil { // the caller's own cancel or deadline: never poison the shared cache
		return ans
	}
	if tailscaleCached.known && tailscaleCached.listen == l.addr && !rulesKnown {
		prev := tailscaleCached.ans
		if ans.Name == "" {
			ans.Name = prev.Name
		}
		if l.tailnet {
			merged := make([]ReachAddress, 0, 1+len(prev.Addresses))
			merged = append(merged, ReachAddress{Address: "http://" + l.addr, Kind: ReachKindListen})
			for _, a := range prev.Addresses {
				if a.Kind != ReachKindListen {
					merged = append(merged, a)
				}
			}
			ans.Addresses = merged
		} else {
			ans.Addresses = prev.Addresses
		}
		ans.OtherPort, ans.OtherAddress = prev.OtherPort, prev.OtherAddress
	}
	tailscaleCached.known, tailscaleCached.at, tailscaleCached.listen, tailscaleCached.ans = true, tailscaleNow(), l.addr, ans
	return ans
}

// notInstalled is the answer where tailscaleFind finds no CLI, for why.
func notInstalled(why error) Reach {
	return Reach{State: ReachNotInstalled, Title: reachOnlyHere, Addresses: []ReachAddress{},
		Reason: "obor finds no Tailscale on this machine (" + why.Error() + "). With it, your phone and other computers " +
			"can open obor web."}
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
// rulesKnown is false when the rules could not be read, so the caller keeps the last known ways in.
func tailscaleReach(ctx context.Context, listen string, bin tailscaleBin, run tailscaleCmd) (Reach, bool) {
	l := parseReachListen(listen)
	ctx, cancel := context.WithTimeout(ctx, tailscaleWait)
	defer cancel()
	on := ""
	if !l.tailnet && bin.word != "" {
		on = bin.word + " serve --bg " + strconv.Itoa(l.port)
	}
	couldNotAsk := func(why string) Reach {
		return Reach{State: ReachCouldNotAsk, Title: reachNotKnown, Addresses: []ReachAddress{}, On: on,
			Reason: "could not ask Tailscale: " + why}
	}
	st, err := tailscaleStatusRead(ctx, bin, run)
	if err != nil {
		return couldNotAsk(err.Error()), false
	}
	switch st.BackendState {
	case "Running", "Stopped", "Starting", "NoState", "NeedsLogin", "NeedsMachineAuth":
	default:
		return couldNotAsk(fmt.Sprintf("BackendState %q is not one obor knows", st.BackendState)), false
	}
	name := tailscaleSelfName(st)
	serveOut, serr := run(ctx, bin.path, "serve", "status", "--json")
	rulesKnown := false
	var addresses []ReachAddress
	if l.tailnet {
		addresses = []ReachAddress{{Address: "http://" + l.addr, Kind: ReachKindListen}}
	}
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
			rules, op, oa := tailscaleRules(sv, name, l, bin.word)
			addresses = append(addresses, rules...)
			otherPort, otherAddress = op, oa
		}
	}
	if addresses == nil {
		addresses = []ReachAddress{}
	}
	r := Reach{Name: name, Addresses: addresses, On: on, OtherPort: otherPort, OtherAddress: otherAddress,
		rulesKnown: rulesKnown}
	switch st.BackendState {
	case "Running":
		switch {
		case hasKind(addresses, ReachKindFunnel):
			r.State, r.Title = ReachFunnel, "Anyone on the internet can open obor web"
			r.Reason = "A Tailscale Funnel rule forwards to obor web."
			if onlyPaths(addresses) {
				r.Reason += " " + reachNeedsRoot
			}
			r.Warning, r.OffNote = reachOnInternet, "Then look here again: your tailnet may still have a way in."
		case l.tailnet:
			r.State, r.Title = ReachListen, "Your tailnet can open obor web"
			r.Reason = "obor web was started by hand with --listen; it ends with that process."
			if !rulesKnown {
				r.Reason += " obor could not read its rules: " + serveProblem + " (a Funnel rule may be open)."
			}
			if otherPort > 0 {
				r.Reason += " " + elsewhereReason(otherAddress, otherPort, l)
			}
			r.Warning = reachOnTailnet
			if hasRule(addresses) {
				r.OffNote = "A rule turned off does not end the direct listener: it stays open until this obor web ends."
			}
		case serr != nil || serveProblem != "":
			r.State, r.Title = ReachCouldNotAsk, reachNotKnown
			r.Reason = "could not ask Tailscale: " + serveProblem
		case len(addresses) > 0:
			r.State, r.Title = ReachServe, "Your tailnet can open obor web"
			if onlyPaths(addresses) {
				r.Reason = reachNeedsRoot
			}
			r.Warning = reachOnTailnet
			r.OffNote = "This page then stops on your other devices. Only this machine can turn it on again."
			if len(addresses) > 1 {
				r.OffNote = "With all of them off, this page stops on your other devices. Only this machine can turn it on again."
			}
		case otherPort > 0:
			r.State, r.Title = ReachOtherPort, reachCannot
			r.Reason = elsewhereReason(otherAddress, otherPort, l)
			r.OnNote = onNote(r)
		default:
			r.State, r.Title = ReachNoRule, reachOnlyHere
			r.Reason = fmt.Sprintf("Tailscale runs, and no tailscale serve rule forwards to %s.", l.addr)
			r.OnNote = onNote(r)
		}
	case "Stopped":
		r.State, r.Title = ReachStopped, reachCannot+": Tailscale is stopped"
		switch {
		case hasKind(addresses, ReachKindFunnel):
			r.Reason = "A Funnel rule is in place: starting Tailscale opens obor web to the whole internet, at " +
				firstFunnel(addresses) + "/."
			if onlyPaths(addresses) {
				r.Reason += " " + reachNeedsRoot
			}
		case len(addresses) > 0:
			switch {
			case onlyPaths(addresses):
				r.Reason = "The rule is in place, on a path: " + addresses[0].Address + "/. " + reachNeedsRoot
			case addresses[0].Kind == ReachKindListen:
				r.Reason = "The direct listener is in place: " + addresses[0].Address + "/ works again once Tailscale runs."
			default:
				r.Reason = "The rule is in place: " + addresses[0].Address + "/ works again once Tailscale runs."
			}
			if !rulesKnown {
				r.Reason += " obor could not read its rules: " + serveProblem + " (a Funnel rule may be open)."
			}
			if otherPort > 0 {
				r.Reason += " " + elsewhereReason(otherAddress, otherPort, l)
			}
		case !rulesKnown:
			r.Reason = "obor could not read its rules: " + serveProblem + " (a Funnel rule may be open)."
		default:
			r.Title = reachOnlyHere
			r.Reason = "Tailscale is stopped, and no rule forwards to obor web. Start Tailscale first."
			r.OnNote = onNote(r)
		}
	case "Starting", "NoState":
		r.State, r.Title = ReachStarting, "Tailscale is starting"
		r.Reason = "Whether other devices can open obor web shows here in a moment."
	case "NeedsLogin":
		r.State, r.Title = ReachSignedOut, reachCannot+": Tailscale is signed out"
		r.Reason = "Sign in with the Tailscale app, or run " + bin.word + " up in a terminal on this machine."
	case "NeedsMachineAuth":
		r.State, r.Title = ReachSignedOut, reachCannot+": this machine waits for approval"
		r.Reason = "Approve it in the Tailscale admin console."
	}
	return r, rulesKnown
}

// elsewhereReason words a rule that forwards to something other than this listener, for another port or address.
func elsewhereReason(otherAddress string, otherPort int, l reachListen) string {
	if otherPort == l.port {
		return fmt.Sprintf("A rule forwards %s/ to another address, not this obor web at %s.", otherAddress, l.addr)
	}
	return fmt.Sprintf("A rule forwards %s/ to port %d, not obor web's port %d.", otherAddress, otherPort, l.port)
}

// onNote is what r's on command gives: the address it forwards, or the program that has that address now.
func onNote(r Reach) string {
	address := "this machine's https address"
	if r.Name != "" {
		address = "https://" + r.Name
		if r.OtherAddress == address {
			return fmt.Sprintf("Check first what uses port %d: the address is the same, so that program may lose it. ",
				r.OtherPort) + reachNoLogin
		}
		address += "/"
	}
	return "Tailscale then forwards " + address + " to obor web, after restarts too. " + reachNoLogin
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

// tailscaleRules reads serve's rules, background then foreground: every handler that proxies to this listener's
// root (on any mounted path, whose mount Tailscale strips before proxying) is a rule leading to obor web, with its
// kind and off command (empty for a foreground rule, which has no off command); any other handler with a target is
// the "other" (its port and address too), the one at the address the on command takes (https, port 443, the root)
// before any other. Addresses are primary first: https before http, root mount before a path, port 443 first, then
// numeric port. Only rules for this machine's name count when the name is known.
func tailscaleRules(sv tailscaleServe, name string, l reachListen, word string) (addresses []ReachAddress, otherPort int, otherAddress string) {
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
				targetHost, targetPort, root := proxyTarget(h.Proxy)
				addr := ruleAddress(host, servePort, mount, cfg.TCP)
				here := targetPort > 0 && addr != "" && l.targetIsHere(targetHost, targetPort, root)
				if here {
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
				if targetPort > 0 && !here && (targetPort != l.port || root) && (otherPort == 0 || addr == "https://"+host) {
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

// hasRule is whether addresses lists a serve or Funnel rule beside the direct listener.
func hasRule(addresses []ReachAddress) bool {
	return slices.ContainsFunc(addresses, func(a ReachAddress) bool { return a.Kind != ReachKindListen })
}

// hasKind is whether any address is of kind.
func hasKind(addresses []ReachAddress, kind string) bool {
	return slices.ContainsFunc(addresses, func(a ReachAddress) bool { return a.Kind == kind })
}

// firstFunnel is the first Funnel rule's address ("": none).
func firstFunnel(addresses []ReachAddress) string {
	for _, a := range addresses {
		if a.Kind == ReachKindFunnel {
			return a.Address
		}
	}
	return ""
}

// proxyTarget is the host and local port a serve handler's Proxy forwards to, and whether it forwards to its root
// (no path beyond "/"). A handler that is not an HTTP proxy has port 0. A bare port forwards to localhost.
func proxyTarget(proxy string) (host string, port int, root bool) {
	raw := strings.TrimSpace(proxy)
	if raw == "" {
		return "", 0, false
	}
	if n, err := strconv.Atoi(raw); err == nil && n > 0 {
		return "localhost", n, true
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", 0, false
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "http", "https", "https+insecure", "https-insecure":
	default:
		return "", 0, false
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
		return "", 0, false
	}
	host = strings.ToLower(u.Hostname())
	if host == "" {
		return "", 0, false
	}
	return host, n, u.Path == "" || u.Path == "/"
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
