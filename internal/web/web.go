// Package web is `obor web`: a localhost page for every obor project on the machine. It serves the read model's
// JSON — each project's view as view.Build builds it for `obor status --json` (view.Load), the pages' narrow reads
// (view.LoadTask, LoadAgent, LoadSetup, the v1 agent rows' view.LoadRows) and the drill-down pages of
// view.Detail — plus the page itself: a Svelte app whose source is web/ at the repo's root, built by `make web`
// into dist/ here, committed and embedded (the Go build needs no Node; TestDistFresh fails when dist/ is older than
// web/'s sources). The agent-session reads under /api/v1 (session.go: meta, agents, attention and a stream;
// feed.go: every project's feed) are the contract a later app shares with the page.
// Its own process, never inside serve: serve is the one writer with a replayed state machine, and a handler in its process
// would share its restarts. Loopback, the Mac's Tailscale address (ListenAddr) or, behind `tailscale serve`'s HTTPS
// proxy, this Mac's Tailscale DNS name (Tailscale: read without holding up start, retried until Tailscale answers),
// no auth: other remote access is an SSH tunnel. GET /api/reach answers whether other devices can open it (reach.go).
//
// Thirteen verbs, the write routes (writeRoutes): the owner's setup edits from the Setup page, POST /api/config (a list
// of config changes, one commit) and POST /api/pause (set or clear the pause), the agent-session writes POST
// /api/v1/agent/prompt (type the owner's text into an agent's pane), POST /api/v1/agent/interrupt (end an agent's
// turn), POST /api/v1/agent/start (start a stopped agent) and POST /api/v1/task/resume (the owner's word to a lane
// worker's task, obor resume's request), the Fits' release POST /api/v1/fits/release (`obor fit off`: the terminal
// view's Fits released, fitoff.go), the Settings page's POST /api/settings/save and POST /api/settings/test
// (settings.go), POST /api/plugins/save and POST /api/plugins/enable (plugins.go), and the Shown pages' POST
// /api/shown/seen and POST /api/shown/delete (shown.go). None but the release, the settings save, the two plugin
// writes and the two shown writes writes anything itself: each other write is a request
// to the project's serve (its app socket), the one writer; serve not running is 503. The release ends a hold this
// obor web keeps in memory; the settings save and the plugin writes are obor web's own — each protected by its
// file's own lock, the two saves by a revision check too, not a serve request — and the test note submits through the
// desktop backend and writes nothing. The shown writes are obor web's own files in the project's
// .obor/state/shown/ (internal/shown), not a serve request. Every other route is GET or HEAD only (405). Every request, on every route, must arrive under one of obor web's names — a loopback
// name on any port (localhost, 127.0.0.1, ::1: the page itself, an SSH tunnel on any local port), this Mac's Tailscale
// DNS name (Server.Tailscale, under `tailscale serve`), or the listen address itself (Server.Listen: the Mac's Tailscale
// IP and port) — so a DNS rebinding page reads nothing (403). A POST is taken only on those thirteen routes and only when
// its Origin is the page's own origin — http://<Host>, or https://<Tailscale> behind `tailscale serve` — and its
// Content-Type application/json (403 otherwise): a page on another origin cannot send one.
package web

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/help"
	"obor/internal/osnotify"
	"obor/internal/project"
	"obor/internal/settings"
	"obor/internal/store"
	"obor/internal/sysproc"
	"obor/internal/terminal"
	"obor/internal/view"
)

// DefaultPort and DefaultListen are the port and address obor web listens on without --listen: localhost, a fixed
// port (said at start).
const (
	DefaultPort   = 6267
	DefaultListen = "127.0.0.1:6267"
)

// The server's bounds: one status request's wait.
const (
	askTimeout  = 5 * time.Second
	defaultView = 20 // worded events in a project's view (obor status --json carries 20 too)
)

// Server is obor web's handlers over the machine's projects. The zero value is the real thing: project.Projects,
// view.Load for the overview, and view.LoadTask / LoadAgent / LoadSetup for the pages; a test injects them.
type Server struct {
	Projects func() []project.Project // the machine's projects (default: project.Projects)
	// Listed is the machine's projects with the stopped ones, each marked, for /api/machine (default: project.Listed).
	Listed func() []project.ListedProject
	Build  func(context.Context, string) (view.Project, error) // one project's view by root (default: view.Load)
	// Rows is the agent rows' narrow read (default: view.LoadRows): serve's answer, the config and the store's lane
	// rows, with no git and no ps. The v1 agents route, the list feed and a stream's status read rows, never the
	// overview.
	Rows func(context.Context, string) (view.Rows, error)
	// Config loads the config of the project at root (default: config.Load): the terminal socket reads it once per
	// input message for web.control, the agent class's verbs and the terminal's paste limit.
	Config func(root string) (*config.Config, error)
	// Process is the process info of the project at root's panes, the overview's background scan: its own terminal's
	// (nil, or a nil answer: none read).
	Process func(root string) func(ctx context.Context, pane string) (port.ProcessInfo, error)
	// Task, Agent and Setup are the drill-down pages' narrow reads (defaults: view.LoadTask, view.LoadAgent,
	// view.LoadSetup): a page never builds the overview.
	Task  func(context.Context, string) (view.Detail, error)
	Agent func(context.Context, string) (view.Detail, error)
	Setup func(context.Context, string) (view.Setup, error)
	// Git runs the git reads of the default setup read's lane table (nil: project.GitCtx): a test's lanes are files.
	Git    func(ctx context.Context, dir string, args ...string) (string, error)
	Events int // worded events in a view (0: 20)
	// Listen is the address obor web listens on (cmd/obor sets it): a Host that is this address itself, IP and port
	// (the Mac's Tailscale address, ListenAddr), is one of its names too ("": none).
	Listen string
	// Reach answers GET /api/reach: whether other devices can open this obor web at the server's listen address
	// (default: TailscaleReach). A test injects it, so no test runs the tailscale CLI.
	Reach func(ctx context.Context, listen string) Reach
	// Call is a request to the serve of the project at root (default: wire.Verdict on its socket; no socket:
	// errServeDown).
	Call func(ctx context.Context, root string, r wire.Req) (string, error)
	// Kit is the kit's root, whose README.md /api/help reads ("": project.KitRoot).
	Kit string
	// Docs is each project's doc list, cached per HEAD, git index and each doc's file stat (zero value: real git), for
	// /api/docs, /api/doc and /api/docsearch.
	Docs view.DocCache
	// Term opens an agent's pane for the terminal view (/api/v1/agent/term): its raw stream, bound to ctx, and the
	// control that types into it, with launch's refusals (nil: the route answers unreadable; cmd/obor wires it through
	// the project's terminal).
	Term func(ctx context.Context, root, agent string) (TermPane, error)
	// Notify shows an owner note on the desktop path alone and names the backend that showed it, and Withdraw removes
	// the one shown under a key: WatchInternet's (nil Notify: it sends none; cmd/obor wires both).
	Notify   func(ctx context.Context, n osnotify.Note) (backend string, err error)
	Withdraw func(ctx context.Context, key string) error
	// reached hands each Reach answer to WatchInternet.
	reached reachBox
	// CommitDate is the date of a git plugin's commit in its checkout at dir, zero when it cannot be read (nil: no plugin
	// row has one; cmd/obor wires git).
	CommitDate func(ctx context.Context, dir, commit string) time.Time
	// Env is the machine environment the settings file and the plugins' files live in (settings.Path of it), for
	// /api/settings, its save, /api/projects' muted rows and the plugin routes (nil: project.OSEnv).
	Env project.Env
	// Desktop is the machine's desktop notification backend: the settings test note submits
	// through it and GET /api/settings reports its passive state (nil: none; cmd/obor wires the
	// platform's).
	Desktop DesktopNotifier
	// ClickFocus is whether a click on this machine's notes follows notifications.click (macOS, where the obor app
	// runs obor web open on a click): GET /api/settings says so and the Settings page shows the choice only then.
	ClickFocus bool
	// StreamPoll is how often /api/v1/agent/stream polls its reads (0: 1s).
	StreamPoll time.Duration
	// Log receives obor web's own lines: a stream's one line about a read that fails, with its error, when a failure
	// spell begins, never one per poll (nil: os.Stderr).
	Log io.Writer
	// FeedPoll is how often /api/v1/feed/stream reads the agents and the attention items (0: 2s).
	FeedPoll time.Duration
	// CursorPoll is how often /api/v1/feed/stream reads each project's newest seq (0: 300ms).
	CursorPoll time.Duration
	// clock is the feed's clock (nil: time.Now): a test supplies a fake whose passage also grows its rows' fake ages.
	clock func() time.Time
	// fits is the terminal view's Fit per pane (fit.go); recs the projects whose state records this obor web (fitoff.go).
	fits fitBoard
	recs recorded
	// lanes is each lane's last good row, for a build whose git read fails.
	lanes view.LaneMemory
	// shown is the shown pages cached per project (shown.go).
	shown shownCache
	// tailscale is this Mac's Tailscale DNS name (Tailscale): an atomic, since reach sets it while requests run.
	tailscale atomic.Pointer[string]

	// pingEvery and pongWait are the terminal socket's keepalive (0: termPingEvery, termPongWait): a test shortens them.
	pingEvery, pongWait time.Duration
	// writeWait bounds each of the terminal socket's frame writes (0: wsWriteWait): a test shortens it.
	writeWait time.Duration
}

// Tailscale is this Mac's own Tailscale DNS name (lower case, no trailing dot) as the last answer of reach that had one
// gave it: obor web answers https://<name>/ behind `tailscale serve --bg 6267`, whose proxy keeps the page's Host. ""
// while no answer had a name (no CLI, no answer).
func (s *Server) Tailscale() string {
	if name := s.tailscale.Load(); name != nil {
		return *name
	}
	return ""
}

// SetTailscale sets the name Tailscale answers for, safe while requests run, and says whether it is another one than
// before.
func (s *Server) SetTailscale(name string) (changed bool) {
	old := s.tailscale.Swap(&name)
	return old == nil || *old != name
}

// errServeDown is a request the project's serve cannot take: it is not running (503).
var errServeDown = errors.New("obor serve is not running")

// callWait bounds a POST's request to serve: 12 s; an owner prompt's own deadline, above every terminal's send bound;
// a start's wire.StartDeadline, the deadline wire gives the call too (past serve's own minute on a request's effect).
func callWait(c wire.Req) time.Duration {
	switch c.(type) {
	case *wire.OwnerPromptReq:
		return terminal.OwnerPromptDeadline()
	case *wire.AgentStartReq:
		return wire.StartDeadline
	}
	return 12 * time.Second
}

// Handler is the page and the API: /api/projects, /api/machine, /api/view, /api/setup, /api/task, /api/tasks,
// /api/agent, /api/job, /api/cursor, /api/help, /api/docs, /api/doc, /api/docsearch, /api/settings (settings.go),
// /api/plugins and /api/plugins/log (plugins.go) and /api/reach (reach.go), the shown reads /api/shown,
// /api/shown/text and /api/shown/image (shown.go), the agent-session reads
// /api/v1/meta, /api/v1/agents, /api/v1/attention, /api/v1/agent/stream and /api/v1/feed/stream, the terminal view's
// WebSocket /api/v1/agent/term (term.go), the Fits' list /api/v1/fits (fitoff.go), the write routes (writeRoutes), and
// the page for every other path ("/" plus the hash routes the page itself reads).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/projects", s.projectsAPI)
	mux.HandleFunc("/api/machine", s.machineAPI)
	mux.HandleFunc("/api/view", s.viewAPI)
	mux.HandleFunc("/api/setup", s.setupAPI)
	mux.HandleFunc("/api/task", s.taskAPI)
	mux.HandleFunc("/api/tasks", s.tasksAPI)
	mux.HandleFunc("/api/agent", s.agentAPI)
	mux.HandleFunc("/api/job", s.jobAPI)
	mux.HandleFunc("/api/cursor", s.cursorAPI)
	mux.HandleFunc("/api/help", s.helpAPI)
	mux.HandleFunc("/api/docs", s.docsAPI)
	mux.HandleFunc("/api/doc", s.docAPI)
	mux.HandleFunc("/api/docsearch", s.docsearchAPI)
	mux.HandleFunc("/api/settings", s.settingsAPI)
	mux.HandleFunc("/api/plugins", s.pluginsAPI)
	mux.HandleFunc("/api/plugins/log", s.pluginLogAPI)
	mux.HandleFunc("/api/reach", s.reachAPI)
	mux.HandleFunc(shownPath, s.shownAPI)
	mux.HandleFunc(shownTextPath, s.shownTextAPI)
	mux.HandleFunc(shownImagePath, s.shownImageAPI)
	mux.HandleFunc("/api/v1/meta", s.metaAPI)
	mux.HandleFunc("/api/v1/agents", s.agentsAPI)
	mux.HandleFunc("/api/v1/attention", s.attentionAPI)
	mux.HandleFunc(streamPath, s.streamAPI)
	mux.HandleFunc(feedStreamPath, s.feedStreamAPI)
	mux.HandleFunc(termPath, s.termAPI)
	mux.HandleFunc(FitsPath, s.fitsAPI)
	for _, route := range writeRoutes {
		mux.HandleFunc(route.path, func(w http.ResponseWriter, r *http.Request) { route.handler(s, w, r) })
	}
	mux.HandleFunc("/", s.page)
	return gzipHandler(s.methods(mux))
}

// streamPath is the agent stream: its response flushes per event, so gzipHandler never compresses it.
const streamPath = "/api/v1/agent/stream"

// writeRoute is one of obor web's write routes: its path and its handler. It takes a POST, and only a POST.
type writeRoute struct {
	path    string
	handler func(*Server, http.ResponseWriter, *http.Request)
}

// writeRoutes are obor web's write routes, the one list of them: Handler registers them, methods takes a POST on
// them alone and names them in its 405, and the guard's list of web writes matches their paths (WritePaths).
var writeRoutes = []writeRoute{
	{"/api/config", (*Server).configAPI},
	{"/api/pause", (*Server).pauseAPI},
	{"/api/v1/agent/prompt", v1Write(promptReq)},
	{"/api/v1/agent/interrupt", v1Write(interruptReq)},
	{"/api/v1/agent/start", v1Write(startReq)},
	{"/api/v1/task/resume", v1Write(resumeReq)},
	{FitsReleasePath, (*Server).fitsReleaseAPI},
	{"/api/settings/save", (*Server).settingsSaveAPI},
	{"/api/settings/test", (*Server).settingsTestAPI},
	{"/api/plugins/save", (*Server).pluginSaveAPI},
	{"/api/plugins/enable", (*Server).pluginEnableAPI},
	{shownSeenPath, (*Server).shownSeenAPI},
	{shownDeletePath, (*Server).shownDeleteAPI},
}

// WritePaths are the write routes' paths, in writeRoutes' order.
func WritePaths() []string {
	paths := make([]string, len(writeRoutes))
	for i, route := range writeRoutes {
		paths[i] = route.path
	}
	return paths
}

// postOnly is the 405 of a request no route takes: the write routes' paths, the only ones a POST reaches.
var postOnly = func() string {
	paths := WritePaths()
	last := len(paths) - 1
	return "obor web takes a POST on " + strings.Join(paths[:last], ", ") + " and " + paths[last] + " only"
}()

// BuildHeader names the embedded page's build on every /api/ response: the page keeps the build it loaded with and
// offers a reload when a later response names another one, so a UI change reaches a tab that was open before it.
const BuildHeader = "X-Obor-Build"

// buildID is the build id of the page in fsys: the sha256 of its index.html (which names the hashed bundle), first 12
// hex digits. A `make web` changes it, a rebuild of the binary alone does not.
func buildID(fsys fs.FS) string {
	index, err := fs.ReadFile(fsys, "index.html")
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(index)
	return hex.EncodeToString(sum[:])[:12]
}

// pageBuild is the embedded page's build id, read once.
var pageBuild = sync.OnceValue(func() string { return buildID(distFS) })

// methods is the request check in front of every route: no page may frame obor web (X-Frame-Options and a
// frame-ancestors CSP on every response, so a crafted page cannot frame Send, Interrupt, Resume or Setup's switch),
// no frame in its page loads an address (frame-src), and no browser reads a response as another type (nosniff);
// the Host must be one of obor web's names (answersTo, learnsHost; 403); then GET and HEAD everywhere but the write
// routes, POST only on those and only from the page itself (sameOrigin; 403), and anything else 405. Every /api/
// response, refusal or not, names the page's build.
func (s *Server) methods(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		// a srcdoc frame inherits this policy: a script-src here would stop every shown page's scripts
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'; frame-src 'none'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			if id := pageBuild(); id != "" {
				w.Header().Set(BuildHeader, id)
			}
		}
		if !s.answersTo(r.Host) && !s.learnsHost(r) {
			fail(w, http.StatusForbidden, "Host "+strconv.Quote(r.Host)+" is not a name obor web answers to ("+
				s.hostNames()+")")
			return
		}
		write := slices.ContainsFunc(writeRoutes, func(route writeRoute) bool { return route.path == r.URL.Path })
		switch {
		case write && r.Method == http.MethodPost:
			if why := s.sameOrigin(r); why != "" {
				fail(w, http.StatusForbidden, why)
				return
			}
		case !write && (r.Method == http.MethodGet || r.Method == http.MethodHead):
		case write:
			w.Header().Set("Allow", "POST")
			fail(w, http.StatusMethodNotAllowed, r.URL.Path+" takes a POST only")
			return
		default:
			w.Header().Set("Allow", "GET, HEAD")
			fail(w, http.StatusMethodNotAllowed, postOnly)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// originCheck is why a request is not the page's own ("": it is): its Origin is neither http://<Host> (another page, or
// another local port's page) nor, with a Tailscale name, https://<Tailscale> (the page `tailscale serve`'s HTTPS proxy
// serves, whatever Host the proxy sends). Its Host was checked (methods, or termAPI's own upgrade). Every write route
// and the terminal's WebSocket ask it.
func (s *Server) originCheck(r *http.Request) string {
	o := r.Header.Get("Origin")
	own := "http://" + r.Host
	want := own
	if ts := s.Tailscale(); ts != "" {
		https := "https://" + ts
		if o == https {
			return ""
		}
		want += " or " + https
		if s.ruleOrigin(r.Context(), o) {
			return ""
		}
	}
	if o != own {
		return "Origin " + strconv.Quote(o) + " is not this page's (" + want + ")"
	}
	return ""
}

// sameOrigin is why a POST is not the page's own ("": it is): its Origin is not this page's (originCheck), or its body
// is not application/json (a form post another page could send).
func (s *Server) sameOrigin(r *http.Request) string {
	if why := s.originCheck(r); why != "" {
		return why
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		return "Content-Type " + strconv.Quote(r.Header.Get("Content-Type")) + " is not application/json"
	}
	return ""
}

// hostName is a Host header's name without its port, lower case ("[::1]:6267" is "::1").
func hostName(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.ToLower(strings.Trim(host, "[]"))
}

// loopback is whether name is localhost or a loopback IP.
func loopback(name string) bool {
	ip := net.ParseIP(name)
	return name == "localhost" || ip != nil && ip.IsLoopback()
}

// hostNames is obor web's names as a Host refusal lists them.
func (s *Server) hostNames() string {
	names := "localhost, 127.0.0.1, [::1], its listen address"
	if ts := s.Tailscale(); ts != "" {
		names += ", " + ts
	}
	return names
}

// answersTo is whether host (a request's Host) is one of obor web's names: a loopback name on any port (the page itself,
// an SSH tunnel on any local port), the Tailscale name (Tailscale: the page `tailscale serve` proxies, any port), or the
// listen address itself (Listen: its IP and port). Any other Host is a DNS rebinding name, or a proxy the owner did not
// name.
func (s *Server) answersTo(host string) bool {
	name := hostName(host)
	return name != "" && (loopback(name) || name == s.Tailscale() || s.isListen(host))
}

// learnsHost is the second check of a Host that answersTo refused: it reads Tailscale once (reach), since the Host may be
// a name Tailscale has had only since the last read, and asks answersTo again. The read ends within askTimeout and
// outlives a caller that hangs up, so its answer is cached and a flood of foreign Hosts costs one read per
// tailscaleCacheFor.
func (s *Server) learnsHost(r *http.Request) bool {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), askTimeout)
	defer cancel()
	s.reach(ctx)
	return s.answersTo(r.Host)
}

// isListen is whether host (a request's Host) is Listen's IP and port.
func (s *Server) isListen(host string) bool {
	if s.Listen == "" {
		return false
	}
	want, err := netip.ParseAddrPort(s.Listen)
	if err != nil {
		return false
	}
	got, err := netip.ParseAddrPort(host)
	return err == nil && got == want
}

// ProjectsEntry is one row of /api/projects: the project's name and root, whether serve is up, its busy and free lanes,
// its needs-you count (serve's needs-you records), its queue length (the merge loop's tasks and the dispatches waiting),
// the steps running without an agent, the agents at work (Roles: the role agents working or with a brief waiting, plus
// the lead when it is working) with how many of them are working (Working), the agents waiting for the owner's input
// (Waiting), the unseen shown pages (ShownNew: pages whose seen_rev is below rev), and why its view could not be built.
type ProjectsEntry struct {
	Name     string         `json:"name"`
	Root     string         `json:"root"`
	Up       bool           `json:"up"`
	Busy     int            `json:"busy"`
	Working  int            `json:"working"` // the agents at work: the listed ones whose pane works
	Free     int            `json:"free"`
	NeedsYou int            `json:"needs_you"`
	Queue    int            `json:"queue"`
	ShownNew int            `json:"shown_new"`
	Running  []view.Running `json:"running"`
	Roles    []view.Role    `json:"roles"`
	// Waiting is the agents whose pane waits at a prompt (serve's status blocked: a question, a permission or trust
	// dialog): the lead, the role agents and the lanes' workers. Counted apart from NeedsYou.
	Waiting []Waiting `json:"waiting"`
	// Background is how many long-running background processes the project's agents have.
	Background int `json:"background"`
	// Lanes is each lane's state column and task (the fleet page's lane strip), FullCheck the last full check,
	// Paused the pause in force and Events the project's newest worded events (at most fleetEvents).
	Lanes     []LaneDot       `json:"lanes"`
	FullCheck *view.FullCheck `json:"full_check"`
	Paused    *view.Pause     `json:"paused"`
	// OwnerWait is the owner-wait in force (serve's status): what the lead waits on and since when, shown on the
	// project's card (nil: none).
	OwnerWait *wire.OwnerWaitStatus `json:"owner_wait,omitempty"`
	// ReviewOpen is the open review and its stage (the fleet page's RV-n badge; nil: none open).
	ReviewOpen *wire.ReviewOpenStatus `json:"review_open,omitempty"`
	// Muted is whether the project's notifications are muted in the machine settings now (null
	// while the settings file does not load: each serve keeps the last settings it read, so obor web
	// cannot know), MuteUntil until when (Unix seconds; 0: no expiry, an indefinite mute or no mute)
	// and MuteUntilText that end on the host's clock (untilText). Zone and Offset are the host's
	// current zone and UTC offset (seconds east) at the same clock (zoneOffset), so the sidebar
	// names the clock a mute end is on where the browser's differs.
	Muted         *bool        `json:"muted"`
	MuteUntil     int64        `json:"mute_until"`
	MuteUntilText string       `json:"mute_until_text,omitempty"`
	Zone          string       `json:"zone"`
	Offset        int          `json:"offset"`
	Events        []view.Event `json:"events"`
	Error         string       `json:"error,omitempty"`
}

// LaneDot is one lane as the fleet page shows it: its name, its state column, its configured type, whether it is free
// and its task (view.Task: a free lane's is its last branch's id alone); a busy lane's task is the view's, with
// what the fleet's running list shows (its title, serve's state and step of it, the agent), and since when the column
// holds (epoch seconds). The task's lane is the dot's own.
type LaneDot struct {
	Lane   string `json:"lane"`
	Column string `json:"column"`
	Type   string `json:"type,omitempty"`
	Free   bool   `json:"free"`
	Since  *int64 `json:"since,omitempty"`
	view.Task
}

// Waiting is an agent waiting for the owner's input: its name, its role (a lane's worker: "worker", with its lane),
// whether its pane is blocked at a prompt, since when its wait began (epoch seconds; 0: unknown), its note (what it
// waits for, shown as text; "": none): at a prompt, its pane's note (as the terminal says), and, when serve's status
// says it waits on the owner rather than at a dialog, that wait (waitOwner), since when and why. At is what a
// blocked agent waits at (waitingAt; "": not blocked). An agent that is both blocked and waiting on the owner is one
// entry.
type Waiting struct {
	Agent   string `json:"agent"`
	Role    string `json:"role"`
	Lane    string `json:"lane,omitempty"`
	Blocked bool   `json:"blocked,omitempty"`
	Since   int64  `json:"since,omitempty"`
	Note    string `json:"note,omitempty"`
	At      string `json:"at,omitempty"`
	// Waits, WaitsSince, WaitsWhy: why it waits on the owner ("owner"; "": not a wait of serve's), since when (epoch
	// seconds) and the line the page shows as is.
	Waits      string `json:"waits,omitempty"`
	WaitsSince int64  `json:"waits_since,omitempty"`
	WaitsWhy   string `json:"waits_why,omitempty"`
}

// waitingOf is v's agents that wait on the owner at now (epoch seconds): the lead, the role agents, then each lane's
// worker. An agent whose pane is blocked at a prompt is listed with its blocked flag, pane's since and note; one serve's
// status says waits on the owner is listed with its wait's since and why; an agent that is both is listed once, both
// on the entry.
func waitingOf(v view.Project, now int64) []Waiting {
	out := []Waiting{}
	since := func(age int64) int64 { return now - age }
	add := func(agent, role, lane, status, note string, age int64) {
		waits, at, why := agentWait(v, agent)
		blocked := status == "blocked"
		if !blocked && waits == "" {
			return
		}
		w := Waiting{Agent: agent, Role: role, Lane: lane}
		if blocked {
			w.Blocked, w.Since, w.Note, w.At = true, since(age), note, waitingAt(note)
		}
		if waits != "" {
			if !blocked {
				w.Since = at
			}
			w.Waits, w.WaitsSince, w.WaitsWhy = waits, at, why
		}
		out = append(out, w)
	}
	if v.Lead != nil {
		add(v.Lead.Agent, "lead", "", v.Lead.Status, v.Lead.Note, v.Lead.Age)
	}
	for _, r := range v.Roles {
		add(r.Agent, r.Role, "", r.Status, r.Note, r.Age)
	}
	for _, l := range v.Lanes {
		add(l.Agent, "worker", l.Name, l.AgentStatus, l.AgentNote, laneAge(v, l))
	}
	return out
}

// atDialog is what a blocked agent waits at (Waiting.At) when its pane's note names no dialog type.
const atDialog = "dialog"

// waitingAt is what a blocked agent waits at, from what serve's status already holds (no screen read): the dialog type
// its pane's note names (agents.DialogOf: a question, a permission or a trust dialog), else dialog.
func waitingAt(note string) string {
	if d := agents.DialogOf(note); d != "" {
		return d
	}
	return atDialog
}

// fleetEvents is how many of each project's newest events /api/projects carries.
const fleetEvents = 5

// projectsAPI is the machine's projects with their counts. The machine settings are read once,
// before the build loop, so every row's muted fields come from one read at the server's clock — a
// row whose view fails to build carries them too; a read that fails leaves them unknown.
func (s *Server) projectsAPI(w http.ResponseWriter, r *http.Request) {
	set, _, serr := settings.Load(s.envOf())
	now := s.feedTime()
	zone, offset := zoneOffset(now)
	out := make([]ProjectsEntry, 0)
	for _, p := range s.projects() {
		e := ProjectsEntry{Name: p.Name, Root: p.Root, Zone: zone, Offset: offset, Running: []view.Running{}, Roles: []view.Role{},
			Waiting: []Waiting{}, Lanes: []LaneDot{}, Events: []view.Event{}, ShownNew: s.shownNew(p.Root)}
		if serr == nil {
			muted, until := settings.Muted(set, p.Name, now)
			e.Muted, e.MuteUntil, e.MuteUntilText = &muted, until, untilUnixText(until, now)
		}
		ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
		v, err := s.build(ctx, p.Root)
		cancel()
		if err != nil {
			e.Error = err.Error()
		} else {
			e.Up, e.NeedsYou, e.Queue = v.Serve.Up, len(v.NeedsYou), len(v.Queue.Merge)+len(v.Queue.Waiting)
			e.Running = append(e.Running, v.Running...)
			e.Background = v.BackgroundCount()
			e.Waiting = waitingOf(v, s.feedTime().Unix())
			e.FullCheck, e.Paused, e.ReviewOpen = v.FullCheck, v.Paused, v.ReviewOpen
			e.OwnerWait = v.OwnerWait
			e.Events = append(e.Events, v.Events[:min(fleetEvents, len(v.Events))]...)
			for _, r := range v.Roles {
				if r.Status == "working" || r.Brief != nil { // a brief waiting to be delivered counts, as on the project page
					e.Roles = append(e.Roles, r)
				}
			}
			if v.Lead != nil && v.Lead.Status == "working" { // the lead is no lane's agent: it counts as at work here
				e.Roles = append(e.Roles, *v.Lead)
			}
			for _, r := range e.Roles { // the agents at work, a brief waiting aside: serve's status says who works
				if r.Status == "working" {
					e.Working++
				}
			}
			for _, l := range v.Lanes {
				d := LaneDot{Lane: l.Name, Column: l.Column, Type: l.Type, Free: l.Free}
				if l.Task != "" {
					d.Task.Task = l.Task
				}
				if l.Free { // a free lane keeps its last branch's task
					e.Free++
				} else {
					if l.Task != "" {
						d.Task = v.Tasks[l.Task]
					}
					d.Agent, d.Since = l.Agent, l.Since
					e.Busy++
				}
				e.Lanes = append(e.Lanes, d)
			}
		}
		out = append(out, e)
	}
	writeJSON(w, http.StatusOK, out)
}

// Machine is /api/machine: how many of the machine's projects run (they are /api/projects' rows) and the names of its
// stopped ones, so a page with no project to show tells a machine that has none from one whose projects are stopped.
// Names, counts and booleans only: nothing here describes the Mac (a path, its PATH, the home directory).
type Machine struct {
	Running int      `json:"running"`
	Stopped []string `json:"stopped"`
}

// machineAPI is /api/machine, from one read of the machine's project list.
func (s *Server) machineAPI(w http.ResponseWriter, r *http.Request) {
	m := Machine{Stopped: []string{}}
	for _, p := range s.listed() {
		if p.Stopped {
			m.Stopped = append(m.Stopped, p.Name)
		} else {
			m.Running++
		}
	}
	writeJSON(w, http.StatusOK, m)
}

// viewAPI is /api/view?project=<name>: the project's view, the struct `obor status --json` prints.
func (s *Server) viewAPI(w http.ResponseWriter, r *http.Request) {
	p, ok := s.project(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
	defer cancel()
	v, err := s.build(ctx, p.Root)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// setupAPI is /api/setup?project=<name>: the project's setup read model, read narrow: its config, the
// lane states, serve's role rows and the store's dispatch records, never the whole overview.
func (s *Server) setupAPI(w http.ResponseWriter, r *http.Request) {
	p, ok := s.project(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
	defer cancel()
	setup, err := s.setupRead(ctx, p.Root)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, setup)
}

// taskAPI is /api/task?project=<name>&task=<id>: the task's page, from the narrow task read.
func (s *Server) taskAPI(w http.ResponseWriter, r *http.Request) {
	d, id, ok := s.detail(w, r, "task", s.taskRead)
	if !ok {
		return
	}
	t, ok := d.Task(id)
	if !ok {
		fail(w, http.StatusNotFound, "no such task: "+id)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

// tasksAPI is /api/tasks?project=<name>: every task the store knows (view.Detail.TaskList), newest activity first,
// from the task page's narrow read.
func (s *Server) tasksAPI(w http.ResponseWriter, r *http.Request) {
	p, ok := s.project(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
	defer cancel()
	d, err := s.taskRead(ctx, p.Root)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	d.Root = p.Root
	writeJSON(w, http.StatusOK, d.TaskList())
}

// agentAPI is /api/agent?project=<name>&agent=<name>: the agent's page, from the narrow agent read.
func (s *Server) agentAPI(w http.ResponseWriter, r *http.Request) {
	d, name, ok := s.detail(w, r, "agent", s.agentRead)
	if !ok {
		return
	}
	a, ok := d.Agent(name)
	if !ok {
		fail(w, http.StatusNotFound, "no such agent: "+name)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

// jobAPI is /api/job?project=<name>&job=<id>: the job's prompt text (the project's root is all the lookup needs: no
// view).
func (s *Server) jobAPI(w http.ResponseWriter, r *http.Request) {
	p, ok := s.project(w, r)
	if !ok {
		return
	}
	id := r.URL.Query().Get("job")
	if id == "" {
		fail(w, http.StatusBadRequest, "missing job")
		return
	}
	prompt, ok := view.Detail{Root: p.Root}.Job(id)
	if !ok {
		fail(w, http.StatusNotFound, "no such job: "+id)
		return
	}
	writeJSON(w, http.StatusOK, prompt)
}

// Help is /api/help: every obor command (help.Commands) by group, README's opening paragraph (help.Intro) and its
// "First steps", "Requirements", "Install" and "Set up a project" sections.
type Help struct {
	Groups   []string       `json:"groups"`
	Commands []help.Command `json:"commands"`
	Sections []help.Section `json:"sections"`
	Intro    string         `json:"intro"`
}

// helpAPI is /api/help: the command table and the kit's README sections, read at each request (no copy in the binary).
// An unreadable README or one without those sections is 500, naming why.
func (s *Server) helpAPI(w http.ResponseWriter, r *http.Request) {
	kit := s.Kit
	if kit == "" {
		kit = project.KitRoot(project.OSEnv)
	}
	if kit == "" {
		fail(w, http.StatusInternalServerError, "no kit root: obor web cannot find README.md")
		return
	}
	readme, err := os.ReadFile(filepath.Join(kit, "README.md"))
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	sections, err := help.Sections(string(readme))
	if err != nil {
		fail(w, http.StatusInternalServerError, filepath.Join(kit, "README.md")+": "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, Help{Groups: help.Groups, Commands: help.Commands, Sections: sections, Intro: help.Intro(string(readme))})
}

// docsAPI is /api/docs?project=<name>: the markdown files git's index tracks in the project's main checkout
// (view.DocList), read again when its HEAD or index moves or one of the docs' files does.
func (s *Server) docsAPI(w http.ResponseWriter, r *http.Request) {
	p, ok := s.project(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
	defer cancel()
	l, err := s.Docs.List(ctx, p.Root)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, l)
}

// DocText is /api/doc's answer: one doc's path and text.
type DocText struct {
	Path string `json:"path"`
	Text string `json:"text"`
}

// docAPI is /api/doc?project=<name>&path=<path>: one doc's text, read-only. A path that is not in the project's doc
// list (an untracked or ignored file, one git's index no longer tracks, anything outside the root) is refused (403).
func (s *Server) docAPI(w http.ResponseWriter, r *http.Request) {
	p, ok := s.project(w, r)
	if !ok {
		return
	}
	doc := r.URL.Query().Get("path")
	if doc == "" {
		fail(w, http.StatusBadRequest, "missing path")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
	defer cancel()
	l, err := s.Docs.List(ctx, p.Root)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	text, err := s.Docs.ReadDoc(ctx, p.Root, l, doc)
	switch {
	case errors.Is(err, view.ErrNotADoc):
		fail(w, http.StatusForbidden, err.Error()+": obor web serves only the markdown files git tracks")
	case err != nil:
		fail(w, http.StatusInternalServerError, err.Error())
	default:
		writeJSON(w, http.StatusOK, DocText{Path: doc, Text: text})
	}
}

// docsearchAPI is /api/docsearch?project=<name>&q=<text>: the lines of the project's tracked docs that hold every word
// of q, case aside (view.DocCache.Search), read-only like the other docs routes. A missing q is an empty one: no hits.
func (s *Server) docsearchAPI(w http.ResponseWriter, r *http.Request) {
	p, ok := s.project(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
	defer cancel()
	hits, err := s.Docs.Search(ctx, p.Root, r.URL.Query().Get("q"))
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, hits)
}

// configBody is POST /api/config's body: the changes, each a key path (config.EditKeys) and its new value, and
// the config.json revision the page read them on (the setup's config_rev).
type configBody struct {
	Changes []wire.ConfigChange `json:"changes"`
	Base    string              `json:"base"`
}

// maxChanges bounds one POST /api/config: a setup page has far fewer fields.
const maxChanges = 100

// pauseBody is POST /api/pause's body: a pause's reason and its duration (a Go duration, "": until cleared), or clear;
// with model, that model's pause (obor pause --model).
type pauseBody struct {
	Reason string `json:"reason"`
	For    string `json:"for"`
	Clear  bool   `json:"clear"`
	Model  string `json:"model"`
}

// replyBody is a POST's answer: serve's reply line.
type replyBody struct {
	Reply string `json:"reply"`
}

// configAPI is POST /api/config?project=<name>: the setup changes, one config_set request to the project's serve (it
// validates them together, writes and commits them as one, or refuses them all: a 400 with its reason). The base is
// required: serve refuses the changes when config.json is not the one the page read.
func (s *Server) configAPI(w http.ResponseWriter, r *http.Request) {
	p, ok := s.project(w, r)
	if !ok {
		return
	}
	var b configBody
	if !readBody(w, r, &b) {
		return
	}
	if len(b.Changes) == 0 || len(b.Changes) > maxChanges || b.Base == "" {
		fail(w, http.StatusBadRequest, fmt.Sprintf("changes (1 to %d) and the base the page read are required", maxChanges))
		return
	}
	for _, c := range b.Changes {
		if c.Key == "" || len(c.Value) == 0 {
			fail(w, http.StatusBadRequest, "every change needs a key and a value")
			return
		}
	}
	s.ask(w, r, p, &wire.ConfigSetReq{Changes: b.Changes, Base: b.Base, Source: "web"})
}

// pauseAPI is POST /api/pause?project=<name>: set the project's pause (a reason, an optional duration) or clear it,
// the pause request obor pause sends.
func (s *Server) pauseAPI(w http.ResponseWriter, r *http.Request) {
	p, ok := s.project(w, r)
	if !ok {
		return
	}
	var b pauseBody
	if !readBody(w, r, &b) {
		return
	}
	c := &wire.PauseReq{Clear: b.Clear, Model: strings.TrimSpace(b.Model)}
	if !b.Clear {
		c.Why = strings.TrimSpace(b.Reason)
		if c.Why == "" {
			fail(w, http.StatusBadRequest, "a pause needs a reason")
			return
		}
		if b.For != "" {
			d, err := time.ParseDuration(b.For)
			if err != nil || d <= 0 {
				fail(w, http.StatusBadRequest, "for: "+strconv.Quote(b.For)+" is no duration (90m, 3h)")
				return
			}
			c.Until = time.Now().Add(d).Unix()
		}
	}
	s.ask(w, r, p, c)
}

// readBody decodes the request's JSON body into v (at most 64 KiB, unknown fields refused): false when the 400 is
// written.
func readBody(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "unreadable body: "+err.Error())
		return false
	}
	return true
}

// ask sends c (the owner's, from the web: no agent, no role) to p's serve and writes its reply: 200 with the reply,
// 503 when serve is not running, 400 with serve's refusal.
func (s *Server) ask(w http.ResponseWriter, r *http.Request, p project.Project, c wire.Req) {
	*c.Env() = wire.Envelope{Root: p.Root, CallID: wire.NewCallID()}
	ctx, cancel := context.WithTimeout(r.Context(), callWait(c))
	defer cancel()
	call := s.Call
	if call == nil {
		call = serveCall
	}
	reply, err := call(ctx, p.Root, c)
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, replyBody{Reply: reply})
	case errors.Is(err, errServeDown) || errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ENOENT) ||
		errors.Is(err, context.DeadlineExceeded):
		fail(w, http.StatusServiceUnavailable, fmt.Sprintf("%s: %v", p.Name, err))
	default:
		fail(w, http.StatusBadRequest, err.Error())
	}
}

// serveCall is Server.Call's default: wire.Verdict on the project's socket; no socket is errServeDown at once (no
// retries for a serve that is not there).
func serveCall(ctx context.Context, root string, c wire.Req) (string, error) {
	sock := wire.SocketPath(root)
	if _, err := os.Stat(sock); err != nil {
		return "", fmt.Errorf("%w (no %s): obor start starts it", errServeDown, sock)
	}
	return wire.Verdict(ctx, sock, c)
}

// detail is the request's project's Detail as read returns it and the value of param: ok false when the response is
// already written (an unknown project, a missing param or a read that fails).
func (s *Server) detail(w http.ResponseWriter, r *http.Request, param string,
	read func(context.Context, string) (view.Detail, error)) (view.Detail, string, bool) {
	p, ok := s.project(w, r)
	if !ok {
		return view.Detail{}, "", false
	}
	id := r.URL.Query().Get(param)
	if id == "" {
		fail(w, http.StatusBadRequest, "missing "+param)
		return view.Detail{}, "", false
	}
	ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
	defer cancel()
	d, err := read(ctx, p.Root)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return view.Detail{}, "", false
	}
	d.Root = p.Root
	return d, id, true
}

// taskRead is the task page's read (default: view.LoadTask).
func (s *Server) taskRead(ctx context.Context, root string) (view.Detail, error) {
	if s.Task != nil {
		return s.Task(ctx, root)
	}
	return view.LoadTask(ctx, root)
}

// agentRead is the agent page's read (default: view.LoadAgent).
func (s *Server) agentRead(ctx context.Context, root string) (view.Detail, error) {
	if s.Agent != nil {
		return s.Agent(ctx, root)
	}
	return view.LoadAgent(ctx, root)
}

// setupRead is the setup page's read (default: view.LoadSetup).
func (s *Server) setupRead(ctx context.Context, root string) (view.Setup, error) {
	if s.Setup != nil {
		return s.Setup(ctx, root)
	}
	return view.LoadSetup(ctx, root, s.Git)
}

// Cursor is /api/cursor's answer: the seq of the project's newest record, what a page's first read is current past
// until the feed's cursor event for its project passes it.
type Cursor struct {
	Seq int64 `json:"seq"`
}

// cursorAPI is /api/cursor?project=<name>: the project's newest record's seq and nothing else (no store: 0), read
// without building the view.
func (s *Server) cursorAPI(w http.ResponseWriter, r *http.Request) {
	p, ok := s.project(w, r)
	if !ok {
		return
	}
	seq, err := storeSeq(p.Root)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, Cursor{Seq: seq})
}

// storeSeq is the seq of the newest record in the store of the project at root (no store: 0), read without the view.
func storeSeq(root string) (int64, error) {
	db, _ := store.OpenAt(root)
	if db != nil {
		defer db.Close()
	}
	return view.NewestSeq(db)
}

// dist is the built page (web/, `make web`): index.html, its hashed assets and source.sha256.
//
//go:embed all:dist
var dist embed.FS

// distFS is dist/ as the page's root.
var distFS, _ = fs.Sub(dist, "dist")

// assets serves the built page's hashed files: a name never changes its content, so they are cached for good.
var assets = http.FileServerFS(distFS)

// page is the built page: its hashed files under /assets/, and index.html for every other path (the page routes by
// the URL's hash).
func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		fail(w, http.StatusNotFound, "no such route: "+r.URL.Path)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/assets/") {
		if _, err := fs.Stat(distFS, strings.TrimPrefix(r.URL.Path, "/")); err != nil {
			fail(w, http.StatusNotFound, "no such file: "+r.URL.Path)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		assets.ServeHTTP(w, r)
		return
	}
	index, err := fs.ReadFile(distFS, "index.html")
	if err != nil {
		fail(w, http.StatusInternalServerError, "the page is not built: make web")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(index)
}

// project is the project the request names: ok false when it names none or an unknown one (the response is written).
func (s *Server) project(w http.ResponseWriter, r *http.Request) (project.Project, bool) {
	name := r.URL.Query().Get("project")
	if name == "" {
		fail(w, http.StatusBadRequest, "missing project")
		return project.Project{}, false
	}
	for _, p := range s.projects() {
		if p.Name == name {
			return p, true
		}
	}
	fail(w, http.StatusNotFound, "no such project: "+name)
	return project.Project{}, false
}

// projects is the machine's projects.
func (s *Server) projects() []project.Project {
	if s.Projects != nil {
		return s.Projects()
	}
	return project.Projects(project.OSEnv)
}

// listed is the machine's projects, stopped ones too.
func (s *Server) listed() []project.ListedProject {
	if s.Listed != nil {
		return s.Listed()
	}
	return project.Listed(project.OSEnv)
}

// build is one project's view, as obor status --json builds it.
func (s *Server) build(ctx context.Context, root string) (view.Project, error) {
	if s.Build != nil {
		return s.Build(ctx, root)
	}
	n := s.Events
	if n <= 0 {
		n = defaultView
	}
	var info func(ctx context.Context, pane string) (port.ProcessInfo, error)
	if s.Process != nil {
		info = s.Process(root)
	}
	return view.Load(ctx, root, time.Now(), n, info, &s.lanes)
}

// tailnet is Tailscale's address ranges: its CGNAT IPv4 block and its IPv6 ULA prefix (owner 12-07: obor web may
// listen on the Mac's Tailscale address, to test).
var tailnet = []netip.Prefix{netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("fd7a:115c:a1e0::/48")}

// tailnetRanges is tailnet as a refusal names it.
const tailnetRanges = "100.64.0.0/10, fd7a:115c:a1e0::/48"

// Tailnet is whether host (an IP, no port) is in Tailscale's ranges.
func Tailnet(host string) bool {
	ip, err := netip.ParseAddr(host)
	if err != nil || ip.Zone() != "" {
		return false
	}
	ip = ip.Unmap()
	return slices.ContainsFunc(tailnet, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// ListenAddr is a --listen value as an address to serve on: "" is DefaultListen; a loopback host, or an IP in
// Tailscale's ranges (Tailnet: the phone over the tailnet, no SSH tunnel; no login); any other host — a LAN address,
// and no host at all (":6267", every interface) — is refused.
func ListenAddr(listen string) (string, error) {
	if listen == "" {
		listen = DefaultListen
	}
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "", fmt.Errorf("--listen %q: %v (want 127.0.0.1:<port>)", listen, err)
	}
	if host == "" {
		return "", fmt.Errorf("--listen %q: no host: obor web listens on loopback (127.0.0.1:%s) or a Tailscale IP "+
			"(%s) only", listen, port, tailnetRanges)
	}
	if host != "localhost" {
		if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() && !Tailnet(host) {
			return "", fmt.Errorf("--listen %q: %s is neither loopback nor a Tailscale address: obor web listens on "+
				"127.0.0.1 or the Mac's Tailscale IP (%s) only", listen, host, tailnetRanges)
		}
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 0 || n > 65535 {
		return "", fmt.Errorf("--listen %q: %q is no port", listen, port)
	}
	return net.JoinHostPort(host, port), nil
}

// tailscaleWait bounds one read of Tailscale's CLI (tailscaleReach).
const tailscaleWait = 2 * time.Second

// tailscaleApp is Tailscale's Mac app's own CLI: the App Store and standalone apps put no `tailscale` on PATH unless
// the owner installs it, so the app's binary is the fallback.
var tailscaleApp = "/Applications/Tailscale.app/Contents/MacOS/Tailscale"

// tailscaleStatus is the part of `tailscale status --json` obor web reads: the backend state and the machine's own
// DNS name.
type tailscaleStatus struct {
	BackendState string `json:"BackendState"`
	Self         struct {
		DNSName string `json:"DNSName"`
	} `json:"Self"`
}

// tailscaleSelfName is the machine's own DNS name from a parsed status, lower case and with no trailing dot.
func tailscaleSelfName(st tailscaleStatus) string {
	return strings.ToLower(strings.TrimSuffix(st.Self.DNSName, "."))
}

// tailscaleStatusRead is one bounded `tailscale status --json` read (within tailscaleWait) and parse.
func tailscaleStatusRead(ctx context.Context, bin tailscaleBin, run tailscaleCmd) (tailscaleStatus, error) {
	ctx, cancel := context.WithTimeout(ctx, tailscaleWait)
	defer cancel()
	out, err := run(ctx, bin.path, "status", "--json")
	if err != nil {
		return tailscaleStatus{}, errors.New(tailscaleCmdErr(ctx, "tailscale status --json", err))
	}
	var st tailscaleStatus
	if err := json.Unmarshal(out, &st); err != nil {
		return tailscaleStatus{}, fmt.Errorf("tailscale status --json: %w", err)
	}
	return st, nil
}

// tailscaleBin is the tailscale CLI obor web runs and the word its copy commands use: tailscale when it is on PATH,
// else Tailscale's Mac app path quoted for a shell.
type tailscaleBin struct {
	path string
	word string
}

// tailscaleCLI finds the tailscale binary obor web asks: the one on PATH, else Tailscale's Mac app.
func tailscaleCLI() (tailscaleBin, error) {
	if path, err := exec.LookPath("tailscale"); err == nil {
		return tailscaleBin{path: path, word: "tailscale"}, nil
	}
	if path, err := exec.LookPath(tailscaleApp); err == nil {
		return tailscaleBin{path: path, word: quoteTailscalePath(path)}, nil
	}
	return tailscaleBin{}, fmt.Errorf("no tailscale CLI: neither tailscale on PATH nor %s", tailscaleApp)
}

// quoteTailscalePath is path as one shell word, always quoted: the Mac app's path copy commands use.
func quoteTailscalePath(path string) string {
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}

// tailscaleGrace and tailscaleWaitDelay bound a tailscale command whose shell wrapper died on cancel but whose child
// still holds stdout: the group gets TERM, then KILL after tailscaleGrace, and Output gives up on its pipes after
// tailscaleWaitDelay.
const (
	tailscaleGrace     = 100 * time.Millisecond
	tailscaleWaitDelay = 200 * time.Millisecond
)

// tailscaleFind and tailscaleExec are the CLI lookup and command runner obor web's Tailscale reads use; a test stubs
// them, so no test runs the tailscale CLI. A run's process group is killed on cancel and cleaned up afterwards, so a
// wrapper script's child is not left holding stdout.
var (
	tailscaleFind = tailscaleCLI
	tailscaleExec = func(ctx context.Context, path string, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, path, args...)
		cleanup := sysproc.Group(cmd, tailscaleGrace)
		defer cleanup()
		cmd.WaitDelay = tailscaleWaitDelay
		return cmd.Output()
	}
)

// tailscaleErrText is a failed tailscale command's error, with stderr's first line from *exec.ExitError when it has one.
func tailscaleErrText(err error) string {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if line := firstLine(string(ee.Stderr)); line != "" {
			return err.Error() + ": " + line
		}
	}
	return err.Error()
}

// firstLine is s trimmed with only its first line.
func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// logf writes one of obor web's own lines to Server.Log (os.Stderr when nil).
func (s *Server) logf(format string, a ...any) {
	w := s.Log
	if w == nil {
		w = os.Stderr
	}
	fmt.Fprintf(w, "obor web: "+format+"\n", a...)
}

// writeJSON writes v as the response body.
func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

// fail writes one error as the response body.
func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, struct {
		Error string `json:"error"`
	}{msg})
}
