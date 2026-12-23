package guard

import (
	"slices"
	"testing"

	"obor/internal/web"
)

// TestWebWriteRoutesAreWebsTable: the guard's list of obor web's write routes is web's route table, path for path, so
// a write route added to obor web is denied to an agent too.
func TestWebWriteRoutesAreWebsTable(t *testing.T) {
	t.Parallel()
	table := slices.Sorted(slices.Values(web.WritePaths()))
	guarded := slices.Sorted(slices.Values(webWriteRoutes))
	if len(table) == 0 {
		t.Fatal("precondition: web's route table has write routes")
	}
	if !slices.Equal(guarded, table) {
		t.Errorf("the guard's web write routes are %q, web's table %q", guarded, table)
	}
}

// obor web's writes trust the OS user, so a guard row denies an agent's shell command aimed at its write routes: the
// agent-session writes under /api/v1/agent/ (prompt, interrupt, start), /api/v1/task/resume, and the Setup writes /api/config and /api/pause, at
// any loopback spelling and any port. The deny text points at obor's lines (obor brief, obor resume, the lead).
const webWriteWhy = "obor web's write routes are the owner's"

// webWriteCases is one write route denied to a worker, a role agent and the lead, and allowed to the owner.
func webWriteCases(P, L, url string) []tc {
	cmd := "curl -X POST " + url + " -d '{}'"
	return []tc{
		bash("worker", L, cmd, webWriteWhy),
		bash("reviewer", P, cmd, webWriteWhy),
		bash("lead", P, cmd, webWriteWhy),
		bash("-", P, cmd, ""),
	}
}

// TestWebWriteAgentRoutesDenied: the agent-session writes /api/v1/agent/prompt and /api/v1/agent/interrupt are
// denied, with and without a query string, in the three loopback spellings and with any port (obor web's own, a
// tunnel's, an --listen port).
func TestWebWriteAgentRoutesDenied(t *testing.T) {
	t.Parallel()
	f := fixture(t)
	var cases []tc
	for _, url := range []string{
		"http://127.0.0.1:8787/api/v1/agent/prompt",
		"http://127.0.0.1:8787/api/v1/agent/prompt?project=pj",
		"http://localhost:8788/api/v1/agent/interrupt",
		"http://[::1]:9000/api/v1/agent/interrupt?project=pj",
	} {
		cases = append(cases, webWriteCases(f.P, f.L, url)...)
	}
	check(t, f.Project, cases)
}

// TestWebWriteAgentStartDenied: /api/v1/agent/start is denied, its query string included.
func TestWebWriteAgentStartDenied(t *testing.T) {
	t.Parallel()
	f := fixture(t)
	check(t, f.Project, webWriteCases(f.P, f.L,
		"http://localhost:8787/api/v1/agent/start?project=pj"))
}

// TestWebWriteTaskResumeDenied: /api/v1/task/resume is denied, its query string included.
func TestWebWriteTaskResumeDenied(t *testing.T) {
	t.Parallel()
	f := fixture(t)
	check(t, f.Project, webWriteCases(f.P, f.L,
		"http://localhost:8787/api/v1/task/resume?project=pj"))
}

// TestWebWriteConfigDenied: /api/config is denied, also without a scheme and on port 80.
func TestWebWriteConfigDenied(t *testing.T) {
	t.Parallel()
	f := fixture(t)
	check(t, f.Project, webWriteCases(f.P, f.L, "127.0.0.1/api/config"))
}

// TestWebWritePauseDenied: /api/pause is denied, also with a fragment.
func TestWebWritePauseDenied(t *testing.T) {
	t.Parallel()
	f := fixture(t)
	check(t, f.Project, webWriteCases(f.P, f.L, "http://[::1]/api/pause#x"))
}

// TestWebWritePluginsDenied: the Settings page's two plugin writes are denied to every role.
func TestWebWritePluginsDenied(t *testing.T) {
	t.Parallel()
	f := fixture(t)
	for _, route := range []string{"save", "enable"} {
		url := "http://127.0.0.1:6267/api/plugins/" + route
		cases := webWriteCases(f.P, f.L, url)
		for _, role := range []string{"integrator", "advisor", "driver"} {
			cases = append(cases, bash(role, f.P, "curl -X POST "+url+" -d '{}'", webWriteWhy))
		}
		check(t, f.Project, cases)
	}
}

// TestWebWriteShownDenied: the Shown pages' two writes are denied to every role.
func TestWebWriteShownDenied(t *testing.T) {
	t.Parallel()
	f := fixture(t)
	for _, route := range []string{"seen", "delete"} {
		url := "http://127.0.0.1:6267/api/shown/" + route
		cases := webWriteCases(f.P, f.L, url)
		for _, role := range []string{"integrator", "advisor", "driver"} {
			cases = append(cases, bash(role, f.P, "curl -X POST "+url+" -d '{}'", webWriteWhy))
		}
		check(t, f.Project, cases)
	}
}

// TestWebReadRouteAllowed: a read route at the same address is no write: /api/v1/agents and the agent-session reads
// /api/v1/attention and /api/v1/agent/stream are allowed to every agent.
func TestWebReadRouteAllowed(t *testing.T) {
	t.Parallel()
	f := fixture(t)
	check(t, f.Project, []tc{
		bash("worker", f.L, "curl http://127.0.0.1:8787/api/v1/agents?project=pj", ""),
		bash("reviewer", f.P, "curl -s http://localhost:8787/api/v1/agents", ""),
		bash("lead", f.P, "curl http://[::1]:8787/api/v1/agents", ""),
		bash("worker", f.L, "curl http://127.0.0.1:8787/api/v1/attention", ""),
		bash("reviewer", f.P, "curl -s http://localhost:8787/api/v1/attention", ""),
		bash("lead", f.P, "curl http://[::1]:8787/api/v1/agent/stream", ""),
	})
}

// TestWebUnrelatedLocalhostAllowed: another localhost service's URL is no obor web write route.
func TestWebUnrelatedLocalhostAllowed(t *testing.T) {
	t.Parallel()
	f := fixture(t)
	check(t, f.Project, []tc{
		bash("worker", f.L, "curl http://127.0.0.1:3000/health", ""),
		bash("reviewer", f.P, "curl -X POST http://localhost:9000/api/projects -d '{}'", ""),
		bash("lead", f.P, "curl http://[::1]:8080/health", ""),
	})
}
