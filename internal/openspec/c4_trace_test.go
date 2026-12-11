package openspec

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func initHermeticC4GitRepo(t *testing.T, manifestYAML string, files map[string]string) (string, string) {
	t.Helper()
	dir := t.TempDir()

	writeRepoFile := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	writeRepoFile("openspec/architecture.yaml", manifestYAML)
	for rel, content := range files {
		writeRepoFile(rel, content)
	}

	runGit := func(args ...string) string {
		t.Helper()
		baseArgs := append([]string{
			"-c", "commit.gpgsign=false",
			"-c", "tag.gpgsign=false",
			"-c", "user.name=Test Engineer",
			"-c", "user.email=test@example.com",
		}, args...)
		cmd := exec.Command("git", baseArgs...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
		return strings.TrimSpace(string(out))
	}

	runGit("init", "-b", "main")
	runGit("add", ".")
	runGit("commit", "-m", "initial fixture")
	rev := runGit("rev-parse", "HEAD")
	return dir, rev
}

func sampleC4FixtureFiles() (string, map[string]string) {
	manifest := `schema_version: v1
repo_id: semyenov/sdd-harness
display_name: CTX
kind: platform
stack: go
default_branch: main
c1:
  system: CTX
  external_actors:
    - developer
  external_systems:
    - postgres-17
containers:
  - id: ctx-hub
    kind: service
    stack: go
    description: CTX Hub -- HTTP server
    exposes:
      - slug: team-hub-and-auth
        kind: api
  - id: ctx
    kind: cli
    stack: go
    description: Unified developer CLI (cmd/ctx)
components:
  - id: store
    description: Persistence layer
    packages:
      - internal/store
    specs:
      - data-model
  - id: api
    description: HTTP API and SSR pages
    packages:
      - internal/api
    specs:
      - c4-architecture-and-multirepo
    allowed_imports:
      - store
  - id: cmd-ctx-serve
    description: Server binary (CTX Hub API)
    packages:
      - cmd/ctx-serve
    allowed_imports:
      - api
      - store
  - id: cmd-ctx
    description: Unified CLI binary
    packages:
      - cmd/ctx
    allowed_imports:
      - store
`

	files := map[string]string{
		"go.mod": "module example.com/demo\n\ngo 1.26\n",
		"internal/store/interface.go": `package store

import "context"

type SpecRecord struct {
	Slug string
}

type SpecProposalStore interface {
	GetSpecByRepoSlug(ctx context.Context, repoName, slug string) (*SpecRecord, error)
}

type Repository interface {
	SpecProposalStore
}
`,
		"internal/store/multirepo_postgres.go": `package store

import "context"

type PGStore struct{}

func NewPGStore() *PGStore {
	return &PGStore{}
}

func (s *PGStore) GetSpecByRepoSlug(ctx context.Context, repoName, slug string) (*SpecRecord, error) {
	return &SpecRecord{Slug: slug}, nil
}
`,
		"internal/api/server.go": `package api

import "example.com/demo/internal/store"

type Dependencies struct {
	Repo store.Repository
}

type Router interface {
	Get(pattern string, fn func())
}

func NewRouter(deps Dependencies) Router {
	return nil
}
`,
		"internal/api/inbox_page.go": `package api

func registerInboxAndThreadHTMLRoutes(r Router, deps Dependencies) {
	r.Get("/specs/{slug}", func() {
		handleGetSpecHTML(deps)
	})
}
`,
		"internal/api/specs_page.go": `package api

import "context"

func handleGetSpecHTML(deps Dependencies) {
	_, _ = deps.Repo.GetSpecByRepoSlug(context.Background(), "semyenov/sdd-harness", "c4-architecture-and-multirepo")
}
`,
		"cmd/ctx-serve/main.go": `package main

import (
	"example.com/demo/internal/api"
	"example.com/demo/internal/store"
)

func main() {
	pgStore := store.NewPGStore()
	_ = api.NewRouter(api.Dependencies{
		Repo: pgStore,
	})
}
`,
		"cmd/ctx/main.go": `package main

import "example.com/demo/internal/store"

func main() {
	_ = store.NewPGStore()
}
`,
	}
	return manifest, files
}

func TestTraceC1ToC4_GetSpecsSlugAndGetSpecByRepoSlugEvidence(t *testing.T) {
	manifest, files := sampleC4FixtureFiles()
	repoRoot, rev := initHermeticC4GitRepo(t, manifest, files)

	res, err := TraceC1ToC4(context.Background(), C4TraceRequest{
		RepoRoot: repoRoot,
		RepoID:   "semyenov/sdd-harness",
		Route:    "GET /specs/{slug}",
		GitRev:   rev,
	})
	if err != nil {
		t.Fatalf("TraceC1ToC4 error: %v", err)
	}
	if res.Status != TraceStatusOK {
		t.Fatalf("expected status %q, got %q (diagnostics=%+v)", TraceStatusOK, res.Status, res.Diagnostics)
	}
	if res.RepoID != "semyenov/sdd-harness" {
		t.Fatalf("expected repo_id semyenov/sdd-harness, got %q", res.RepoID)
	}
	if res.GitRev != rev {
		t.Fatalf("expected git_rev %q, got %q", rev, res.GitRev)
	}

	// Verify C1 -> C2 -> C3 -> C4 nodes exist.
	nodeByID := make(map[string]C4TraceNode, len(res.Nodes))
	for _, n := range res.Nodes {
		nodeByID[n.ID] = n
	}
	if _, ok := nodeByID["c1:CTX"]; !ok {
		t.Fatalf("missing C1 node c1:CTX in %+v", res.Nodes)
	}
	if _, ok := nodeByID["c2:ctx-hub"]; !ok {
		t.Fatalf("missing C2 node c2:ctx-hub in %+v", res.Nodes)
	}
	apiNode, ok := nodeByID["c3:api"]
	if !ok {
		t.Fatalf("missing C3 node c3:api in %+v", res.Nodes)
	}
	if apiNode.OwnershipDeclared == nil || *apiNode.OwnershipDeclared {
		t.Fatalf("expected api ownership_declared=false when container_id is omitted, got %+v", apiNode)
	}
	if !strings.Contains(apiNode.OwnershipNote, UndeclaredOwnershipLabel) {
		t.Fatalf("expected ownership note containing %q, got %q", UndeclaredOwnershipLabel, apiNode.OwnershipNote)
	}

	var foundHandler, foundInterface, foundDI, foundConcrete bool
	for _, n := range res.Nodes {
		if n.Level == "C4" && n.Kind == "handler" && n.Symbol == "handleGetSpecHTML" && n.File == "internal/api/specs_page.go" && n.Line > 0 && n.GitRev == rev {
			foundHandler = true
		}
		if n.Level == "C4" && n.Kind == "interface_method" && strings.Contains(n.Symbol, "GetSpecByRepoSlug") && n.File == "internal/store/interface.go" && n.Line > 0 {
			foundInterface = true
		}
		if n.Level == "C4" && n.Kind == "di_binding" && n.File == "cmd/ctx-serve/main.go" && n.Line > 0 {
			foundDI = true
		}
		if n.Level == "C4" && n.Kind == "concrete_method" && strings.Contains(n.Symbol, "PGStore") && strings.Contains(n.Symbol, "GetSpecByRepoSlug") && n.File == "internal/store/multirepo_postgres.go" && n.Line > 0 {
			foundConcrete = true
		}
	}
	if !foundHandler || !foundInterface || !foundDI || !foundConcrete {
		t.Fatalf("expected handler=%v interface=%v di=%v concrete=%v in nodes: %+v", foundHandler, foundInterface, foundDI, foundConcrete, res.Nodes)
	}

	// Verify all 4 distinct EdgeEvidenceKind values are present and properly separated.
	kindsSeen := make(map[EdgeEvidenceKind]int)
	var hasInterfaceCallEdge, hasDIWiringEdge, hasConcreteImplEdge, hasAllowedImportEdge bool
	for _, e := range res.Edges {
		if e.Evidence.Kind == "" || e.Relation == "" || e.Label == "" {
			t.Fatalf("edge missing required provenance/verb fields: %+v", e)
		}
		kindsSeen[e.Evidence.Kind]++
		if e.Relation == "calls_interface" && e.Evidence.Kind == EdgeEvidenceCodeSymbol && strings.Contains(e.Evidence.Symbol, "GetSpecByRepoSlug") {
			hasInterfaceCallEdge = true
		}
		if e.Relation == "wired_by" && e.Evidence.Kind == EdgeEvidenceDIWiring && e.Evidence.File == "cmd/ctx-serve/main.go" && strings.Contains(e.Evidence.ConcreteType, "PGStore") {
			hasDIWiringEdge = true
		}
		if e.Relation == "implemented_by" && e.Evidence.Kind == EdgeEvidenceCodeSymbol && e.Evidence.File == "internal/store/multirepo_postgres.go" {
			hasConcreteImplEdge = true
		}
		if e.Relation == "allowed_import" && e.Evidence.Kind == EdgeEvidenceAllowedImport && e.From == "c3:api" && e.To == "c3:store" {
			hasAllowedImportEdge = true
		}
	}
	for _, wantKind := range []EdgeEvidenceKind{
		EdgeEvidenceManifestDeclaration,
		EdgeEvidenceAllowedImport,
		EdgeEvidenceCodeSymbol,
		EdgeEvidenceDIWiring,
	} {
		if kindsSeen[wantKind] == 0 {
			t.Fatalf("expected at least one edge with evidence kind %q; seen=%+v", wantKind, kindsSeen)
		}
	}
	if !hasInterfaceCallEdge || !hasDIWiringEdge || !hasConcreteImplEdge || !hasAllowedImportEdge {
		t.Fatalf("missing required separated edges: iface=%v di=%v impl=%v allowed_import=%v\nedges=%+v",
			hasInterfaceCallEdge, hasDIWiringEdge, hasConcreteImplEdge, hasAllowedImportEdge, res.Edges)
	}
}

func TestTraceC1ToC4_UndeclaredContainerOwnershipSharedLibrary(t *testing.T) {
	manifest, files := sampleC4FixtureFiles()
	repoRoot, rev := initHermeticC4GitRepo(t, manifest, files)

	revRes, err := ReverseResolveC4(context.Background(), C4ReverseRequest{
		RepoRoot: repoRoot,
		Symbol:   "PGStore.GetSpecByRepoSlug",
		GitRev:   rev,
	})
	if err != nil {
		t.Fatalf("ReverseResolveC4 error: %v", err)
	}
	if revRes.Status != TraceStatusOK {
		t.Fatalf("expected status ok, got %q (diag=%+v)", revRes.Status, revRes.Diagnostics)
	}
	if revRes.Component == nil || revRes.Component.ID != "store" {
		t.Fatalf("expected component store, got %+v", revRes.Component)
	}
	if revRes.Component.OwnershipDeclared {
		t.Fatalf("expected ownership_declared=false for shared library store")
	}
	if !strings.Contains(revRes.Component.OwnershipNote, UndeclaredOwnershipLabel) {
		t.Fatalf("expected undeclared ownership note, got %q", revRes.Component.OwnershipNote)
	}
	usedIDs := make([]string, 0, len(revRes.Component.UsedByContainers))
	for _, u := range revRes.Component.UsedByContainers {
		if u.Basis == "" || u.EvidenceKind == "" {
			t.Fatalf("expected basis and evidence kind on container usage: %+v", u)
		}
		usedIDs = append(usedIDs, u.ContainerID)
	}
	if !slices.Contains(usedIDs, "ctx-hub") || !slices.Contains(usedIDs, "ctx") {
		t.Fatalf("expected store used_by_containers to contain both ctx and ctx-hub, got %v", usedIDs)
	}
}

func TestReverseResolveC4_HandlerAndConcreteMethod(t *testing.T) {
	manifest, files := sampleC4FixtureFiles()
	repoRoot, rev := initHermeticC4GitRepo(t, manifest, files)

	// By symbol: handleGetSpecHTML
	resHandler, err := ReverseResolveC4(context.Background(), C4ReverseRequest{
		RepoRoot: repoRoot,
		Symbol:   "handleGetSpecHTML",
		GitRev:   rev,
	})
	if err != nil {
		t.Fatalf("ReverseResolveC4 handler error: %v", err)
	}
	if resHandler.Status != TraceStatusOK || resHandler.RepoID != "semyenov/sdd-harness" {
		t.Fatalf("unexpected handler reverse result: %+v", resHandler)
	}
	if resHandler.Component == nil || resHandler.Component.ID != "api" {
		t.Fatalf("expected component api, got %+v", resHandler.Component)
	}
	if !slices.Equal(resHandler.Specs, []string{"c4-architecture-and-multirepo"}) {
		t.Fatalf("expected specs [c4-architecture-and-multirepo], got %v", resHandler.Specs)
	}
	if resHandler.Match == nil || resHandler.Match.File != "internal/api/specs_page.go" || resHandler.Match.Line <= 0 {
		t.Fatalf("expected match in internal/api/specs_page.go, got %+v", resHandler.Match)
	}

	// By file:line: internal/store/multirepo_postgres.go:11
	resFile, err := ReverseResolveC4(context.Background(), C4ReverseRequest{
		RepoRoot: repoRoot,
		File:     "internal/store/multirepo_postgres.go",
		Line:     11,
		GitRev:   rev,
	})
	if err != nil {
		t.Fatalf("ReverseResolveC4 file:line error: %v", err)
	}
	if resFile.Status != TraceStatusOK || resFile.Component == nil || resFile.Component.ID != "store" {
		t.Fatalf("expected store component for multirepo_postgres.go:11, got %+v", resFile)
	}
	if resFile.Match == nil || !strings.Contains(resFile.Match.Symbol, "GetSpecByRepoSlug") {
		t.Fatalf("expected GetSpecByRepoSlug symbol match, got %+v", resFile.Match)
	}
}

func TestTraceC1ToC4_DiagnosticsAndSafety(t *testing.T) {
	manifest, files := sampleC4FixtureFiles()
	repoRoot, rev := initHermeticC4GitRepo(t, manifest, files)

	// 1. Unavailable Git revision -> rev_unavailable + git_rev_unavailable + zero edges
	resBadRev, err := TraceC1ToC4(context.Background(), C4TraceRequest{
		RepoRoot: repoRoot,
		Route:    "GET /specs/{slug}",
		GitRev:   "deadbeef0000",
	})
	if err != nil {
		t.Fatalf("expected structured diagnostic instead of hard error for missing rev, got %v", err)
	}
	if resBadRev.Status != TraceStatusRevUnavailable || len(resBadRev.Edges) != 0 {
		t.Fatalf("expected rev_unavailable with zero edges, got status=%q edges=%d", resBadRev.Status, len(resBadRev.Edges))
	}
	if !hasDiagnosticCode(resBadRev.Diagnostics, "git_rev_unavailable") {
		t.Fatalf("expected git_rev_unavailable diagnostic, got %+v", resBadRev.Diagnostics)
	}

	// 2. Missing route -> not_found + route_not_found
	resBadRoute, err := TraceC1ToC4(context.Background(), C4TraceRequest{
		RepoRoot: repoRoot,
		Route:    "GET /nonexistent",
		GitRev:   rev,
	})
	if err != nil {
		t.Fatalf("missing route error: %v", err)
	}
	if resBadRoute.Status != TraceStatusNotFound || !hasDiagnosticCode(resBadRoute.Diagnostics, "route_not_found") {
		t.Fatalf("expected not_found + route_not_found, got status=%q diag=%+v", resBadRoute.Status, resBadRoute.Diagnostics)
	}

	// 3. Unsafe Git ref -> validation error fail-closed
	if _, err := TraceC1ToC4(context.Background(), C4TraceRequest{
		RepoRoot: repoRoot,
		Route:    "GET /specs/{slug}",
		GitRev:   "--exec=id",
	}); !errors.Is(err, ErrInvalidTraceInput) {
		t.Fatalf("expected ErrInvalidTraceInput for unsafe rev, got %v", err)
	}

	// 4. Path traversal -> validation error fail-closed
	if _, err := ReverseResolveC4(context.Background(), C4ReverseRequest{
		RepoRoot: repoRoot,
		File:     "../etc/passwd",
		GitRev:   rev,
	}); !errors.Is(err, ErrInvalidTraceInput) {
		t.Fatalf("expected ErrInvalidTraceInput for path traversal, got %v", err)
	}

	// 5. Non-Go stack -> unsupported + non_go_stack_unsupported
	pyManifest := `schema_version: v1
repo_id: acme/py-svc
kind: service
stack: python
components:
  - id: app
    packages:
      - app
`
	pyRoot, pyRev := initHermeticC4GitRepo(t, pyManifest, map[string]string{"app/main.py": "print('ok')\n"})
	resPy, err := TraceC1ToC4(context.Background(), C4TraceRequest{
		RepoRoot: pyRoot,
		Route:    "GET /health",
		GitRev:   pyRev,
	})
	if err != nil {
		t.Fatalf("non-go trace error: %v", err)
	}
	if resPy.Status != TraceStatusUnsupported || !hasDiagnosticCode(resPy.Diagnostics, "non_go_stack_unsupported") {
		t.Fatalf("expected unsupported + non_go_stack_unsupported, got status=%q diag=%+v", resPy.Status, resPy.Diagnostics)
	}
	// 6. Reverse lookup with valid file + missing symbol -> not_found + symbol_not_found
	resMissingSym, err := ReverseResolveC4(context.Background(), C4ReverseRequest{
		RepoRoot: repoRoot,
		File:     "internal/api/specs_page.go",
		Symbol:   "nonExistentFunc",
		GitRev:   rev,
	})
	if err != nil {
		t.Fatalf("missing symbol in file error: %v", err)
	}
	if resMissingSym.Status != TraceStatusNotFound || !hasDiagnosticCode(resMissingSym.Diagnostics, "symbol_not_found") {
		t.Fatalf("expected not_found + symbol_not_found, got status=%q diag=%+v", resMissingSym.Status, resMissingSym.Diagnostics)
	}
}

func TestTraceC1ToC4_DeclaredContainerAndMissingDIWiring(t *testing.T) {
	manifest := `schema_version: v1
repo_id: acme/svc
kind: service
stack: go
c1:
  system: Acme
containers:
  - id: web-hub
    kind: service
    stack: go
    description: Web Hub -- HTTP API
components:
  - id: store
    container_id: web-hub
    packages:
      - internal/store
  - id: api
    container_id: web-hub
    packages:
      - internal/api
    allowed_imports:
      - store
`
	files := map[string]string{
		"go.mod": "module example.com/acme\n\ngo 1.26\n",
		"internal/store/interface.go": `package store

type Repository interface {
	Fetch(id string) string
}
`,
		"internal/api/handler.go": `package api

import "example.com/acme/internal/store"

type Deps struct {
	Repo store.Repository
}

func HandleFetch(deps Deps) {
	_ = deps.Repo.Fetch("1")
}
`,
	}
	repoRoot, rev := initHermeticC4GitRepo(t, manifest, files)

	res, err := TraceC1ToC4(context.Background(), C4TraceRequest{
		RepoRoot: repoRoot,
		Symbol:   "HandleFetch",
		GitRev:   rev,
	})
	if err != nil {
		t.Fatalf("TraceC1ToC4 error: %v", err)
	}
	if res.Status != TraceStatusPartial {
		t.Fatalf("expected partial status when DI wiring is missing, got %q (diag=%+v)", res.Status, res.Diagnostics)
	}
	if !hasDiagnosticCode(res.Diagnostics, "di_wiring_not_found") {
		t.Fatalf("expected di_wiring_not_found diagnostic, got %+v", res.Diagnostics)
	}
	var foundDeclaredAPI bool
	for _, n := range res.Nodes {
		if n.ID == "c3:api" && n.OwnershipDeclared != nil && *n.OwnershipDeclared && n.ContainerID == "web-hub" {
			foundDeclaredAPI = true
		}
	}
	if !foundDeclaredAPI {
		t.Fatalf("expected c3:api with ownership_declared=true and container_id=web-hub, got %+v", res.Nodes)
	}
	for _, e := range res.Edges {
		if e.Evidence.Kind == EdgeEvidenceDIWiring {
			t.Fatalf("must not fabricate di_wiring edge when wiring is absent: %+v", e)
		}
	}
}

func TestTraceC1ToC4_LiveSDDHarnessRepositoryScenario(t *testing.T) {
	// Verify mandatory acceptance scenario 39556801 against the real sdd-harness HEAD commit.
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("abs repo root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repoRoot, "openspec", "architecture.yaml")); err != nil {
		t.Skipf("live architecture.yaml not available: %v", err)
	}

	res, err := TraceC1ToC4(context.Background(), C4TraceRequest{
		RepoRoot: repoRoot,
		RepoID:   "semyenov/sdd-harness",
		Route:    "GET /specs/{slug}",
		GitRev:   "HEAD",
	})
	if err != nil {
		t.Fatalf("live TraceC1ToC4 error: %v", err)
	}
	if res.Status != TraceStatusOK {
		t.Fatalf("expected live status ok, got %q (diag=%+v)", res.Status, res.Diagnostics)
	}
	if len(res.GitRev) < 7 {
		t.Fatalf("expected resolved git commit sha, got %q", res.GitRev)
	}

	var hasHandler, hasIface, hasDI, hasPGImpl, hasAllowed bool
	for _, e := range res.Edges {
		switch {
		case e.Relation == "handles" && e.Evidence.Kind == EdgeEvidenceCodeSymbol && e.Evidence.File == "internal/api/specs_page.go" && e.Evidence.Symbol == "handleGetSpecHTML":
			hasHandler = true
		case e.Relation == "calls_interface" && e.Evidence.Kind == EdgeEvidenceCodeSymbol && strings.Contains(e.Evidence.Symbol, "GetSpecByRepoSlug"):
			hasIface = true
		case e.Relation == "wired_by" && e.Evidence.Kind == EdgeEvidenceDIWiring && e.Evidence.File == "cmd/ctx-serve/main.go" && strings.Contains(e.Evidence.ConcreteType, "PGStore"):
			hasDI = true
		case e.Relation == "implemented_by" && e.Evidence.Kind == EdgeEvidenceCodeSymbol && e.Evidence.File == "internal/store/multirepo_postgres.go" && strings.Contains(e.Evidence.Symbol, "GetSpecByRepoSlug"):
			hasPGImpl = true
		case e.Relation == "allowed_import" && e.Evidence.Kind == EdgeEvidenceAllowedImport && e.From == "c3:api" && e.To == "c3:store":
			hasAllowed = true
		}
	}
	if !hasHandler || !hasIface || !hasDI || !hasPGImpl || !hasAllowed {
		t.Fatalf("live trace missing required provenance: handler=%v iface=%v di=%v pgImpl=%v allowed=%v",
			hasHandler, hasIface, hasDI, hasPGImpl, hasAllowed)
	}

	revRes, err := ReverseResolveC4(context.Background(), C4ReverseRequest{
		RepoRoot: repoRoot,
		Symbol:   "handleGetSpecHTML",
		GitRev:   "HEAD",
	})
	if err != nil {
		t.Fatalf("live ReverseResolveC4 error: %v", err)
	}
	if revRes.Status != TraceStatusOK || revRes.RepoID != "semyenov/sdd-harness" || revRes.Component == nil || revRes.Component.ID != "api" {
		t.Fatalf("unexpected live reverse result: %+v", revRes)
	}
}

func hasDiagnosticCode(diags []TraceDiagnostic, code string) bool {
	for _, d := range diags {
		if d.Code == code {
			return true
		}
	}
	return false
}

func TestC4TraceFiles_LineBudgets(t *testing.T) {
	expectedFiles := []string{
		"c4_trace.go",
		"c4_trace_snapshot.go",
		"c4_trace_index.go",
		"c4_trace_graph.go",
	}
	fset := token.NewFileSet()
	for _, name := range expectedFiles {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("expected decomposed file %s: %v", name, err)
		}
		lines := strings.Count(string(raw), "\n")
		if len(raw) > 0 && raw[len(raw)-1] != '\n' {
			lines++
		}
		if lines >= 1000 {
			t.Errorf("%s has %d lines, must be strictly < 1000", name, lines)
		}
		af, err := parser.ParseFile(fset, name, raw, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		for _, decl := range af.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			start := fset.Position(fn.Pos()).Line
			end := fset.Position(fn.End()).Line
			fnLines := end - start + 1
			if fnLines > 120 {
				t.Errorf("%s:%s has %d lines, must be <= 120", name, fn.Name.Name, fnLines)
			}
		}
	}
}
