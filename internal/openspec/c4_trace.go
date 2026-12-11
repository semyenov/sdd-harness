package openspec

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// EdgeEvidenceKind задает один из четырех строго разделенных типов оснований связи C1-C4.
type EdgeEvidenceKind string

const (
	// EdgeEvidenceManifestDeclaration -- декларация структуры в openspec/architecture.yaml@<rev>.
	EdgeEvidenceManifestDeclaration EdgeEvidenceKind = "manifest_declaration"
	// EdgeEvidenceAllowedImport -- разрешенный статический импорт C3 -> C3 (не доказывает вызов при запросе).
	EdgeEvidenceAllowedImport EdgeEvidenceKind = "allowed_import"
	// EdgeEvidenceCodeSymbol -- факт из Go AST (маршрут, обработчик, вызов, объявление интерфейса или метода).
	EdgeEvidenceCodeSymbol EdgeEvidenceKind = "code_symbol"
	// EdgeEvidenceDIWiring -- явная привязка реализации интерфейса при запуске (composition root).
	EdgeEvidenceDIWiring EdgeEvidenceKind = "di_wiring"
)

const (
	TraceStatusOK              = "ok"
	TraceStatusPartial         = "partial"
	TraceStatusNotFound        = "not_found"
	TraceStatusRevUnavailable  = "rev_unavailable"
	TraceStatusRepoUnavailable = "repo_unavailable"
	TraceStatusUnsupported     = "unsupported"

	// UndeclaredOwnershipLabel -- стандартная подпись для C3-компонента без заданного container_id.
	UndeclaredOwnershipLabel = "принадлежность не объявлена"

	traceWorktreeRev = "WORKTREE"
)

// ErrInvalidTraceInput возвращается при некорректных или небезопасных параметрах запроса (rev, file, пустой запрос).
var ErrInvalidTraceInput = errors.New("invalid trace input")

// ContainerUsage описывает использование общего C3-компонента конкретным C2-контейнером с основанием.
type ContainerUsage struct {
	ContainerID  string           `json:"container_id"`
	EvidenceKind EdgeEvidenceKind `json:"evidence_kind"`
	ViaComponent string           `json:"via_component,omitempty"`
	SourceFile   string           `json:"source_file,omitempty"`
	Line         int              `json:"line,omitempty"`
	GitRev       string           `json:"git_rev,omitempty"`
	Basis        string           `json:"basis"`
}

// C4TraceNode описывает узел уровня C1, C2, C3 или C4 в графе трассировки.
type C4TraceNode struct {
	ID                string           `json:"id"`
	Level             string           `json:"level"`
	Kind              string           `json:"kind"`
	Label             string           `json:"label"`
	RepoID            string           `json:"repo_id,omitempty"`
	ContainerID       string           `json:"container_id,omitempty"`
	ComponentID       string           `json:"component_id,omitempty"`
	OwnershipDeclared *bool            `json:"ownership_declared,omitempty"`
	OwnershipNote     string           `json:"ownership_note,omitempty"`
	UsedByContainers  []ContainerUsage `json:"used_by_containers,omitempty"`
	Specs             []string         `json:"specs,omitempty"`
	File              string           `json:"file,omitempty"`
	Line              int              `json:"line,omitempty"`
	Symbol            string           `json:"symbol,omitempty"`
	GitRev            string           `json:"git_rev,omitempty"`
}

// EdgeEvidence фиксирует проверяемое основание конкретного ребра графа C1-C4.
type EdgeEvidence struct {
	Kind          EdgeEvidenceKind `json:"kind"`
	Source        string           `json:"source"`
	GitRev        string           `json:"git_rev,omitempty"`
	File          string           `json:"file,omitempty"`
	Line          int              `json:"line,omitempty"`
	Symbol        string           `json:"symbol,omitempty"`
	InterfaceType string           `json:"interface_type,omitempty"`
	ConcreteType  string           `json:"concrete_type,omitempty"`
	Note          string           `json:"note,omitempty"`
}

// C4TraceEdge описывает направленное ребро графа C1-C4 с глаголом и основанием.
type C4TraceEdge struct {
	From     string       `json:"from"`
	To       string       `json:"to"`
	Relation string       `json:"relation"`
	Label    string       `json:"label"`
	Evidence EdgeEvidence `json:"evidence"`
}

// TraceDiagnostic сообщает о пробеле, предупреждении или недоступных данных без домыслов.
type TraceDiagnostic struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Target   string `json:"target,omitempty"`
	GitRev   string `json:"git_rev,omitempty"`
	Message  string `json:"message"`
}

// C4TraceRequest задает параметры прямой трассировки C1 -> C2 -> C3 -> C4.
type C4TraceRequest struct {
	RepoRoot string `json:"repo_root,omitempty"`
	RepoID   string `json:"repo_id,omitempty"`
	Route    string `json:"route,omitempty"`
	Symbol   string `json:"symbol,omitempty"`
	GitRev   string `json:"git_rev,omitempty"`
}

// C4TraceResult содержит граф узлов, типизированных ребер и диагностику трассировки C1-C4.
type C4TraceResult struct {
	RepoID      string            `json:"repo_id,omitempty"`
	GitRev      string            `json:"git_rev,omitempty"`
	QueryRoute  string            `json:"query_route,omitempty"`
	QuerySymbol string            `json:"query_symbol,omitempty"`
	Status      string            `json:"status"`
	Nodes       []C4TraceNode     `json:"nodes"`
	Edges       []C4TraceEdge     `json:"edges"`
	Diagnostics []TraceDiagnostic `json:"diagnostics,omitempty"`
}

// C4ReverseRequest задает параметры обратного перехода из кода C4 к C3/C2/C1 и репозиторию.
type C4ReverseRequest struct {
	RepoRoot string `json:"repo_root,omitempty"`
	RepoID   string `json:"repo_id,omitempty"`
	File     string `json:"file,omitempty"`
	Line     int    `json:"line,omitempty"`
	Symbol   string `json:"symbol,omitempty"`
	GitRev   string `json:"git_rev,omitempty"`
}

// C4ReverseComponent описывает C3-компонент, найденный при обратном резолве.
type C4ReverseComponent struct {
	ID                string           `json:"id"`
	Description       string           `json:"description,omitempty"`
	Packages          []string         `json:"packages,omitempty"`
	Specs             []string         `json:"specs,omitempty"`
	ContainerID       string           `json:"container_id,omitempty"`
	OwnershipDeclared bool             `json:"ownership_declared"`
	OwnershipNote     string           `json:"ownership_note,omitempty"`
	UsedByContainers  []ContainerUsage `json:"used_by_containers,omitempty"`
}

// C4ReverseResult содержит результат обратного перехода из кода C4 в архитектуру C3/C2/C1.
type C4ReverseResult struct {
	RepoID      string              `json:"repo_id,omitempty"`
	GitRev      string              `json:"git_rev,omitempty"`
	Status      string              `json:"status"`
	Match       *C4TraceNode        `json:"match,omitempty"`
	Component   *C4ReverseComponent `json:"component,omitempty"`
	Containers  []C2Container       `json:"containers,omitempty"`
	C1          *C1Context          `json:"c1,omitempty"`
	Specs       []string            `json:"specs,omitempty"`
	Diagnostics []TraceDiagnostic   `json:"diagnostics,omitempty"`
}

// ValidateTraceGitRev проверяет безопасность имени Git-ревизии fail-closed до вызова git.
func ValidateTraceGitRev(rev string) error {
	trimmed := strings.TrimSpace(rev)
	if trimmed == "" || strings.EqualFold(trimmed, traceWorktreeRev) {
		return nil
	}
	if len(trimmed) > 128 {
		return fmt.Errorf("%w: git revision is too long", ErrInvalidTraceInput)
	}
	if strings.HasPrefix(trimmed, "-") {
		return fmt.Errorf("%w: git revision must not start with '-'", ErrInvalidTraceInput)
	}
	if strings.Contains(trimmed, "..") || strings.Contains(trimmed, "@{") || strings.ContainsAny(trimmed, ":\\*?[] \t\r\n") {
		return fmt.Errorf("%w: git revision contains disallowed characters", ErrInvalidTraceInput)
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) {
			return fmt.Errorf("%w: git revision contains control characters", ErrInvalidTraceInput)
		}
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '.' || r == '_' || r == '/' || r == '^' || r == '~' || r == '-' {
			continue
		}
		return fmt.Errorf("%w: git revision contains unsupported character %q", ErrInvalidTraceInput, r)
	}
	return nil
}

// ValidateTraceRelPath проверяет относительный путь файла fail-closed без обхода каталогов.
func ValidateTraceRelPath(relPath string) error {
	trimmed := strings.TrimSpace(relPath)
	if trimmed == "" {
		return fmt.Errorf("%w: file path is empty", ErrInvalidTraceInput)
	}
	if len(trimmed) > 512 {
		return fmt.Errorf("%w: file path is too long", ErrInvalidTraceInput)
	}
	if strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "~") || strings.Contains(trimmed, "\\") {
		return fmt.Errorf("%w: file path must be relative with forward slashes", ErrInvalidTraceInput)
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) {
			return fmt.Errorf("%w: file path contains control characters", ErrInvalidTraceInput)
		}
	}
	for seg := range strings.SplitSeq(trimmed, "/") {
		if seg == ".." {
			return fmt.Errorf("%w: file path must not contain '..'", ErrInvalidTraceInput)
		}
	}
	cleaned := path.Clean(trimmed)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return fmt.Errorf("%w: invalid relative file path", ErrInvalidTraceInput)
	}
	return nil
}

// TraceC1ToC4 строит детерминированный сквозной граф C1 -> C2 -> C3 -> C4 для Go-репозитория.
func TraceC1ToC4(ctx context.Context, req C4TraceRequest) (*C4TraceResult, error) {
	route := strings.TrimSpace(req.Route)
	symbol := strings.TrimSpace(req.Symbol)
	if route == "" && symbol == "" {
		return nil, fmt.Errorf("%w: either route or symbol is required", ErrInvalidTraceInput)
	}
	if err := ValidateTraceGitRev(req.GitRev); err != nil {
		return nil, err
	}
	repoRoot := strings.TrimSpace(req.RepoRoot)
	if repoRoot == "" {
		return nil, fmt.Errorf("%w: repo_root is required", ErrInvalidTraceInput)
	}

	res := &C4TraceResult{
		RepoID:      strings.TrimSpace(req.RepoID),
		QueryRoute:  route,
		QuerySymbol: symbol,
		Status:      TraceStatusOK,
		Nodes:       []C4TraceNode{},
		Edges:       []C4TraceEdge{},
	}

	snap, diag := loadTraceSnapshot(ctx, repoRoot, req.GitRev)
	if diag != nil {
		res.Status = diagStatusForCode(diag.Code)
		res.GitRev = strings.TrimSpace(req.GitRev)
		res.Diagnostics = append(res.Diagnostics, *diag)
		return res, nil
	}
	res.GitRev = snap.gitRev
	res.RepoID = snap.manifest.RepoID

	if snap.manifest.Stack != "go" {
		res.Status = TraceStatusUnsupported
		res.Diagnostics = append(res.Diagnostics, TraceDiagnostic{
			Code:     "non_go_stack_unsupported",
			Severity: "warning",
			Target:   snap.manifest.RepoID,
			GitRev:   snap.gitRev,
			Message:  fmt.Sprintf("Первый выпуск трассировщика C1-C4 поддерживает только stack=go (текущий стек: %s).", snap.manifest.Stack),
		})
		return res, nil
	}

	idx := buildGoTraceIndex(snap)
	g := newTraceGraphBuilder(snap.manifest, snap.gitRev, idx)

	var handlerDecl *goFuncDecl
	var routeReg *goRouteReg
	if route != "" {
		method, routePath := parseRouteQuery(route)
		routeReg = idx.findRoute(method, routePath)
		if routeReg == nil {
			res.Status = TraceStatusNotFound
			res.Diagnostics = append(res.Diagnostics, TraceDiagnostic{
				Code:     "route_not_found",
				Severity: "error",
				Target:   route,
				GitRev:   snap.gitRev,
				Message:  fmt.Sprintf("Маршрут %q не найден в Go AST ревизии %s.", route, shortRev(snap.gitRev)),
			})
			return res, nil
		}
		if routeReg.handlerName != "" {
			handlerDecl = idx.findFuncInPkg(routeReg.relPkg, routeReg.handlerName)
		}
		if handlerDecl == nil {
			res.Status = TraceStatusNotFound
			res.Diagnostics = append(res.Diagnostics, TraceDiagnostic{
				Code:     "symbol_not_found",
				Severity: "error",
				Target:   routeReg.handlerName,
				GitRev:   snap.gitRev,
				Message:  fmt.Sprintf("Обработчик %q маршрута %q не найден в ревизии %s.", routeReg.handlerName, route, shortRev(snap.gitRev)),
			})
			return res, nil
		}
	}

	if symbol != "" && handlerDecl == nil {
		// Сначала проверяем функции/методы, затем методы интерфейсов.
		if fn := idx.findSymbolFunc(symbol); fn != nil {
			handlerDecl = fn
		} else if ifaceMatch := idx.findInterfaceMethodByName(symbol); ifaceMatch != nil {
			g.addC1System()
			g.traceInterfaceMethodChain("", ifaceMatch, nil)
			res.Nodes, res.Edges, res.Diagnostics = g.build()
			return res, nil
		} else {
			res.Status = TraceStatusNotFound
			res.Diagnostics = append(res.Diagnostics, TraceDiagnostic{
				Code:     "symbol_not_found",
				Severity: "error",
				Target:   symbol,
				GitRev:   snap.gitRev,
				Message:  fmt.Sprintf("Символ %q не найден в Go AST ревизии %s.", symbol, shortRev(snap.gitRev)),
			})
			return res, nil
		}
	}

	g.traceHandlerFlow(routeReg, handlerDecl)
	res.Nodes, res.Edges, res.Diagnostics = g.build()
	if hasErrorDiagnostic(res.Diagnostics) && len(res.Edges) > 0 {
		res.Status = TraceStatusPartial
	}
	return res, nil
}

// ReverseResolveC4 выполняет обратный переход из файла/строки или Go-символа к C3/C2/C1 и репозиторию.
func ReverseResolveC4(ctx context.Context, req C4ReverseRequest) (*C4ReverseResult, error) {
	file := strings.TrimSpace(req.File)
	symbol := strings.TrimSpace(req.Symbol)
	if file == "" && symbol == "" {
		return nil, fmt.Errorf("%w: either file or symbol is required", ErrInvalidTraceInput)
	}
	if req.Line < 0 {
		return nil, fmt.Errorf("%w: line must be >= 0", ErrInvalidTraceInput)
	}
	if err := ValidateTraceGitRev(req.GitRev); err != nil {
		return nil, err
	}
	if file != "" {
		if err := ValidateTraceRelPath(file); err != nil {
			return nil, err
		}
		file = path.Clean(file)
	}
	repoRoot := strings.TrimSpace(req.RepoRoot)
	if repoRoot == "" {
		return nil, fmt.Errorf("%w: repo_root is required", ErrInvalidTraceInput)
	}

	res := &C4ReverseResult{
		RepoID: strings.TrimSpace(req.RepoID),
		Status: TraceStatusOK,
	}

	snap, diag := loadTraceSnapshot(ctx, repoRoot, req.GitRev)
	if diag != nil {
		res.Status = diagStatusForCode(diag.Code)
		res.GitRev = strings.TrimSpace(req.GitRev)
		res.Diagnostics = append(res.Diagnostics, *diag)
		return res, nil
	}
	res.GitRev = snap.gitRev
	res.RepoID = snap.manifest.RepoID
	c1Copy := snap.manifest.C1
	res.C1 = &c1Copy

	if snap.manifest.Stack != "go" {
		res.Status = TraceStatusUnsupported
		res.Diagnostics = append(res.Diagnostics, TraceDiagnostic{
			Code:     "non_go_stack_unsupported",
			Severity: "warning",
			Target:   snap.manifest.RepoID,
			GitRev:   snap.gitRev,
			Message:  fmt.Sprintf("Первый выпуск обратного резолва C4 поддерживает только stack=go (текущий стек: %s).", snap.manifest.Stack),
		})
		return res, nil
	}

	idx := buildGoTraceIndex(snap)

	var matchNode *C4TraceNode
	var matchRelPkg string
	if file != "" {
		pf, ok := idx.filesByPath[file]
		if !ok {
			res.Status = TraceStatusNotFound
			res.Diagnostics = append(res.Diagnostics, TraceDiagnostic{
				Code:     "file_not_found",
				Severity: "error",
				Target:   file,
				GitRev:   snap.gitRev,
				Message:  fmt.Sprintf("Файл %q не найден в ревизии %s.", file, shortRev(snap.gitRev)),
			})
			return res, nil
		}
		matchRelPkg = pf.relPkg
		matchNode = idx.matchInFile(pf, req.Line, symbol, snap.manifest.RepoID, snap.gitRev)
		if matchNode == nil {
			res.Status = TraceStatusNotFound
			res.Diagnostics = append(res.Diagnostics, TraceDiagnostic{
				Code:     "symbol_not_found",
				Severity: "error",
				Target:   symbol,
				GitRev:   snap.gitRev,
				Message:  fmt.Sprintf("Символ %q не найден в файле %q ревизии %s.", symbol, file, shortRev(snap.gitRev)),
			})
			return res, nil
		}
	} else {
		if fn := idx.findSymbolFunc(symbol); fn != nil {
			matchRelPkg = fn.relPkg
			matchNode = &C4TraceNode{
				ID:     fmt.Sprintf("c4:%s:%s", fn.file, fn.displaySymbol()),
				Level:  "C4",
				Kind:   fn.nodeKind(),
				Label:  fn.displaySymbol(),
				RepoID: snap.manifest.RepoID,
				File:   fn.file,
				Line:   fn.line,
				Symbol: fn.displaySymbol(),
				GitRev: snap.gitRev,
			}
		} else if iface := idx.findInterfaceMethodByName(symbol); iface != nil {
			matchRelPkg = iface.relPkg
			sym := iface.displaySymbol()
			matchNode = &C4TraceNode{
				ID:     fmt.Sprintf("c4:%s:%s", iface.file, sym),
				Level:  "C4",
				Kind:   "interface_method",
				Label:  sym,
				RepoID: snap.manifest.RepoID,
				File:   iface.file,
				Line:   iface.line,
				Symbol: sym,
				GitRev: snap.gitRev,
			}
		} else {
			res.Status = TraceStatusNotFound
			res.Diagnostics = append(res.Diagnostics, TraceDiagnostic{
				Code:     "symbol_not_found",
				Severity: "error",
				Target:   symbol,
				GitRev:   snap.gitRev,
				Message:  fmt.Sprintf("Символ %q не найден в Go AST ревизии %s.", symbol, shortRev(snap.gitRev)),
			})
			return res, nil
		}
	}

	comp, ok := findComponentForPkg(snap.manifest, matchRelPkg)
	if !ok {
		res.Match = matchNode
		res.Status = TraceStatusPartial
		res.Diagnostics = append(res.Diagnostics, TraceDiagnostic{
			Code:     "component_unmapped",
			Severity: "warning",
			Target:   matchRelPkg,
			GitRev:   snap.gitRev,
			Message:  fmt.Sprintf("Пакет %q не сопоставлен ни с одним C3-компонентом в %s.", matchRelPkg, ArchitectureManifestRelPath),
		})
		return res, nil
	}

	matchNode.ComponentID = comp.ID
	res.Match = matchNode
	ownership := idx.resolveOwnership(snap.manifest, comp)
	revComp := &C4ReverseComponent{
		ID:                comp.ID,
		Description:       comp.Description,
		Packages:          slices.Clone(comp.Packages),
		Specs:             slices.Clone(comp.Specs),
		ContainerID:       ownership.containerID,
		OwnershipDeclared: ownership.declared,
		OwnershipNote:     ownership.note,
		UsedByContainers:  ownership.usedBy,
	}
	res.Component = revComp
	res.Specs = slices.Clone(comp.Specs)

	if !ownership.declared {
		res.Diagnostics = append(res.Diagnostics, TraceDiagnostic{
			Code:     "ownership_undeclared",
			Severity: "info",
			Target:   comp.ID,
			GitRev:   snap.gitRev,
			Message:  fmt.Sprintf("У компонента %q не задан container_id: %s.", comp.ID, UndeclaredOwnershipLabel),
		})
	}

	containerIDs := make(map[string]bool)
	if ownership.containerID != "" {
		containerIDs[ownership.containerID] = true
	}
	for _, u := range ownership.usedBy {
		containerIDs[u.ContainerID] = true
	}
	for _, c2 := range snap.manifest.Containers {
		if containerIDs[c2.ID] {
			res.Containers = append(res.Containers, c2)
		}
	}
	slices.SortFunc(res.Containers, func(a, b C2Container) int {
		return cmp.Compare(a.ID, b.ID)
	})
	return res, nil
}

// --- Git / Worktree Snapshot Loading ---

type traceSnapshot struct {
	repoRoot string
	gitRev   string
	manifest *ArchitectureManifest
	modPath  string
	goFiles  map[string][]byte
}

func diagStatusForCode(code string) string {
	switch code {
	case "git_rev_unavailable":
		return TraceStatusRevUnavailable
	case "repo_source_unavailable":
		return TraceStatusRepoUnavailable
	default:
		return TraceStatusNotFound
	}
}

func loadTraceSnapshot(ctx context.Context, repoRoot, rawRev string) (*traceSnapshot, *TraceDiagnostic) {
	absRoot, err := filepath.Abs(repoRoot)
	if err != nil {
		return nil, &TraceDiagnostic{
			Code:     "repo_source_unavailable",
			Severity: "error",
			Target:   repoRoot,
			Message:  fmt.Sprintf("Не удалось разрешить путь репозитория: %v", err),
		}
	}
	st, err := os.Stat(absRoot)
	if err != nil || !st.IsDir() {
		return nil, &TraceDiagnostic{
			Code:     "repo_source_unavailable",
			Severity: "error",
			Target:   repoRoot,
			Message:  "Локальная копия репозитория недоступна.",
		}
	}

	reqRev := strings.TrimSpace(rawRev)
	useWorktree := strings.EqualFold(reqRev, traceWorktreeRev)
	if !useWorktree && reqRev == "" {
		if !isGitDirPresent(ctx, absRoot) {
			useWorktree = true
		} else {
			reqRev = "HEAD"
		}
	}

	if useWorktree {
		return loadWorktreeSnapshot(absRoot)
	}
	return loadGitRevSnapshot(ctx, absRoot, reqRev)
}

func isGitDirPresent(ctx context.Context, dir string) bool {
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--is-inside-work-tree")
	cmd.Dir = dir
	out, err := cmd.Output()
	return err == nil && strings.TrimSpace(string(out)) == "true"
}

func loadWorktreeSnapshot(absRoot string) (*traceSnapshot, *TraceDiagnostic) {
	root, err := os.OpenRoot(absRoot)
	if err != nil {
		return nil, &TraceDiagnostic{
			Code:     "repo_source_unavailable",
			Severity: "error",
			Target:   absRoot,
			GitRev:   traceWorktreeRev,
			Message:  fmt.Sprintf("Не удалось открыть рабочую копию: %v", err),
		}
	}
	defer root.Close()

	rawManifest, err := root.ReadFile(ArchitectureManifestRelPath)
	if err != nil {
		return nil, &TraceDiagnostic{
			Code:     "manifest_unavailable",
			Severity: "error",
			Target:   ArchitectureManifestRelPath,
			GitRev:   traceWorktreeRev,
			Message:  fmt.Sprintf("Манифест %s недоступен в рабочей копии.", ArchitectureManifestRelPath),
		}
	}
	manifest, err := ParseArchitecture(rawManifest)
	if err != nil {
		return nil, &TraceDiagnostic{
			Code:     "manifest_unavailable",
			Severity: "error",
			Target:   ArchitectureManifestRelPath,
			GitRev:   traceWorktreeRev,
			Message:  fmt.Sprintf("Ошибка разбора %s: %v", ArchitectureManifestRelPath, err),
		}
	}
	snap := &traceSnapshot{
		repoRoot: absRoot,
		gitRev:   traceWorktreeRev,
		manifest: manifest,
		goFiles:  make(map[string][]byte),
	}
	if manifest.Stack != "go" {
		return snap, nil
	}
	if rawMod, mErr := root.ReadFile("go.mod"); mErr == nil {
		snap.modPath = parseGoModModulePath(rawMod)
	}
	_ = fs.WalkDir(root.FS(), ".", func(relSlash string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil //nolint:nilerr // best-effort worktree walk skips unreadable entries
		}
		name := d.Name()
		if d.IsDir() {
			if name == ".git" || name == "vendor" || name == ".worktrees" || name == "node_modules" {
				return fs.SkipDir
			}
			return nil
		}
		if !isTraceableGoFile(relSlash) {
			return nil
		}
		if data, rErr := root.ReadFile(relSlash); rErr == nil {
			snap.goFiles[relSlash] = data
		}
		return nil
	})
	return snap, nil
}

func loadGitRevSnapshot(ctx context.Context, absRoot, reqRev string) (*traceSnapshot, *TraceDiagnostic) {
	revCmd := exec.CommandContext(ctx, "git", "rev-parse", "--verify", "--quiet", reqRev+"^{commit}")
	revCmd.Dir = absRoot
	revOut, err := revCmd.Output()
	if err != nil {
		return nil, &TraceDiagnostic{
			Code:     "git_rev_unavailable",
			Severity: "error",
			Target:   reqRev,
			GitRev:   reqRev,
			Message:  fmt.Sprintf("Git-ревизия %q недоступна в репозитории.", reqRev),
		}
	}
	resolvedRev := strings.TrimSpace(string(revOut))

	rawManifest, err := gitShowBlob(ctx, absRoot, resolvedRev, ArchitectureManifestRelPath)
	if err != nil {
		return nil, &TraceDiagnostic{
			Code:     "manifest_unavailable",
			Severity: "error",
			Target:   ArchitectureManifestRelPath,
			GitRev:   resolvedRev,
			Message:  fmt.Sprintf("Манифест %s отсутствует в ревизии %s.", ArchitectureManifestRelPath, shortRev(resolvedRev)),
		}
	}
	manifest, err := ParseArchitecture(rawManifest)
	if err != nil {
		return nil, &TraceDiagnostic{
			Code:     "manifest_unavailable",
			Severity: "error",
			Target:   ArchitectureManifestRelPath,
			GitRev:   resolvedRev,
			Message:  fmt.Sprintf("Ошибка разбора %s@%s: %v", ArchitectureManifestRelPath, shortRev(resolvedRev), err),
		}
	}

	snap := &traceSnapshot{
		repoRoot: absRoot,
		gitRev:   resolvedRev,
		manifest: manifest,
		goFiles:  make(map[string][]byte),
	}
	if manifest.Stack != "go" {
		return snap, nil
	}

	if rawMod, mErr := gitShowBlob(ctx, absRoot, resolvedRev, "go.mod"); mErr == nil {
		snap.modPath = parseGoModModulePath(rawMod)
	}

	lsCmd := exec.CommandContext(ctx, "git", "ls-tree", "-r", "-z", resolvedRev)
	lsCmd.Dir = absRoot
	lsOut, err := lsCmd.Output()
	if err != nil {
		return snap, nil
	}

	type treeEntry struct {
		oid  string
		path string
	}
	var entries []treeEntry
	for rawRec := range bytes.SplitSeq(lsOut, []byte{0}) {
		if len(rawRec) == 0 {
			continue
		}
		meta, filePath, ok := strings.Cut(string(rawRec), "\t")
		if !ok {
			continue
		}
		fields := strings.Fields(meta)
		if len(fields) < 3 || fields[1] != "blob" {
			continue
		}
		filePath = strings.TrimSpace(filePath)
		if !isTraceableGoFile(filePath) {
			continue
		}
		entries = append(entries, treeEntry{oid: fields[2], path: filePath})
	}
	if len(entries) == 0 {
		return snap, nil
	}

	var stdinBuf bytes.Buffer
	for _, e := range entries {
		stdinBuf.WriteString(e.oid)
		stdinBuf.WriteByte('\n')
	}
	catCmd := exec.CommandContext(ctx, "git", "cat-file", "--batch")
	catCmd.Dir = absRoot
	catCmd.Stdin = &stdinBuf
	catOut, err := catCmd.Output()
	if err != nil {
		return snap, nil
	}

	reader := bufio.NewReader(bytes.NewReader(catOut))
	for _, e := range entries {
		header, hErr := reader.ReadString('\n')
		if hErr != nil {
			break
		}
		parts := strings.Fields(strings.TrimSpace(header))
		if len(parts) < 3 || parts[1] != "blob" {
			continue
		}
		size, sErr := strconv.Atoi(parts[2])
		if sErr != nil || size < 0 {
			break
		}
		buf := make([]byte, size)
		if _, rErr := io.ReadFull(reader, buf); rErr != nil {
			break
		}
		_, _ = reader.ReadByte() // trailing LF after blob
		snap.goFiles[e.path] = buf
	}
	return snap, nil
}

func gitShowBlob(ctx context.Context, absRoot, rev, relPath string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", "show", rev+":"+relPath)
	cmd.Dir = absRoot
	return cmd.Output()
}

func isTraceableGoFile(relPath string) bool {
	if !strings.HasSuffix(relPath, ".go") || strings.HasSuffix(relPath, "_test.go") {
		return false
	}
	if strings.HasSuffix(relPath, "_templ.go") || strings.HasSuffix(relPath, "_gen.go") {
		return false
	}
	if strings.HasPrefix(relPath, "vendor/") || strings.HasPrefix(relPath, ".worktrees/") {
		return false
	}
	return true
}

func parseGoModModulePath(raw []byte) string {
	for line := range strings.SplitSeq(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(trimmed, "module "); ok {
			fields := strings.Fields(rest)
			if len(fields) > 0 {
				return strings.Trim(fields[0], `"`)
			}
		}
	}
	return ""
}

func shortRev(rev string) string {
	if len(rev) > 12 {
		return rev[:12]
	}
	return rev
}

// --- Go AST Index ---

type parsedGoFile struct {
	relPath string
	relPkg  string
	pkgName string
	fset    *token.FileSet
	astFile *ast.File
	imports map[string]string // alias -> internal relPkg
}

type pkgImportEdge struct {
	fromPkg string
	toPkg   string
	file    string
	line    int
}

type structFieldType struct {
	relPkg   string
	typeName string
}

type goInterfaceMethod struct {
	relPkg    string
	pkgName   string
	ifaceName string
	method    string
	file      string
	line      int
}

func (m goInterfaceMethod) displaySymbol() string {
	if m.pkgName != "" {
		return m.pkgName + "." + m.ifaceName + "." + m.method
	}
	return m.ifaceName + "." + m.method
}

type goInterfaceDef struct {
	relPkg   string
	pkgName  string
	name     string
	embedded []structFieldType
	methods  map[string]goInterfaceMethod
}

type goFuncDecl struct {
	relPkg     string
	pkgName    string
	recvType   string // e.g. "PGStore"
	recvPtr    bool
	name       string
	file       string
	line       int
	endLine    int
	decl       *ast.FuncDecl
	parsedFile *parsedGoFile
	returnType *structFieldType // primary returned struct/pointer type (for constructors)
}

func (f goFuncDecl) displaySymbol() string {
	if f.recvType != "" {
		if f.recvPtr {
			return fmt.Sprintf("(*%s.%s).%s", f.pkgName, f.recvType, f.name)
		}
		return fmt.Sprintf("(%s.%s).%s", f.pkgName, f.recvType, f.name)
	}
	return f.name
}

func (f goFuncDecl) nodeKind() string {
	if f.recvType != "" {
		return "concrete_method"
	}
	return "handler"
}

type goRouteReg struct {
	method      string
	path        string
	handlerName string
	relPkg      string
	file        string
	line        int
}

type goDIWiring struct {
	targetStructPkg  string
	targetStructName string
	fieldName        string
	varName          string
	constructorCall  string
	concretePkg      string
	concreteType     string
	concretePtr      bool
	file             string
	line             int
	entrypointPkg    string
}

func (w goDIWiring) formattedConcreteType(pkgNames map[string]string) string {
	pn := pkgNames[w.concretePkg]
	if pn == "" {
		pn = path.Base(w.concretePkg)
	}
	prefix := ""
	if w.concretePtr {
		prefix = "*"
	}
	return prefix + pn + "." + w.concreteType
}

type goTraceIndex struct {
	modPath     string
	gitRev      string
	pkgNames    map[string]string // relPkg -> package name
	filesByPath map[string]*parsedGoFile
	pkgImports  map[string][]pkgImportEdge
	structs     map[string]map[string]map[string]structFieldType // relPkg -> structName -> fieldName -> fieldType
	interfaces  map[string]map[string]*goInterfaceDef            // relPkg -> ifaceName -> def
	funcs       []*goFuncDecl
	routes      []goRouteReg
	wirings     []goDIWiring
}

func buildGoTraceIndex(snap *traceSnapshot) *goTraceIndex {
	idx := &goTraceIndex{
		modPath:     snap.modPath,
		gitRev:      snap.gitRev,
		pkgNames:    make(map[string]string),
		filesByPath: make(map[string]*parsedGoFile, len(snap.goFiles)),
		pkgImports:  make(map[string][]pkgImportEdge),
		structs:     make(map[string]map[string]map[string]structFieldType),
		interfaces:  make(map[string]map[string]*goInterfaceDef),
	}

	paths := make([]string, 0, len(snap.goFiles))
	for p := range snap.goFiles {
		paths = append(paths, p)
	}
	slices.Sort(paths)

	// Pass 1: parse all files, collect imports, types, functions, methods, and routes.
	for _, relPath := range paths {
		src := snap.goFiles[relPath]
		fset := token.NewFileSet()
		af, err := parser.ParseFile(fset, relPath, src, 0)
		if err != nil {
			continue
		}
		relPkg := path.Dir(relPath)
		if relPkg == "" {
			relPkg = "."
		}
		pkgName := af.Name.Name
		idx.pkgNames[relPkg] = pkgName

		pf := &parsedGoFile{
			relPath: relPath,
			relPkg:  relPkg,
			pkgName: pkgName,
			fset:    fset,
			astFile: af,
			imports: make(map[string]string),
		}
		for _, imp := range af.Imports {
			impPath, uErr := strconv.Unquote(imp.Path.Value)
			if uErr != nil {
				continue
			}
			if snap.modPath == "" || (impPath != snap.modPath && !strings.HasPrefix(impPath, snap.modPath+"/")) {
				continue
			}
			targetRel := relPkgPath(impPath, snap.modPath)
			alias := path.Base(targetRel)
			if imp.Name != nil && imp.Name.Name != "" && imp.Name.Name != "_" && imp.Name.Name != "." {
				alias = imp.Name.Name
			}
			pf.imports[alias] = targetRel
			idx.pkgImports[relPkg] = append(idx.pkgImports[relPkg], pkgImportEdge{
				fromPkg: relPkg,
				toPkg:   targetRel,
				file:    relPath,
				line:    fset.Position(imp.Pos()).Line,
			})
		}
		idx.filesByPath[relPath] = pf
		idx.indexFileDecls(pf)
	}

	// Pass 2: collect DI wiring sites in cmd/* after constructors are indexed.
	for _, relPath := range paths {
		if !strings.HasPrefix(relPath, "cmd/") {
			continue
		}
		if pf, ok := idx.filesByPath[relPath]; ok {
			idx.indexDIWirings(pf)
		}
	}

	return idx
}

func (idx *goTraceIndex) indexFileDecls(pf *parsedGoFile) {
	for _, decl := range pf.astFile.Decls {
		switch d := decl.(type) {
		case *ast.GenDecl:
			if d.Tok != token.TYPE {
				continue
			}
			for _, spec := range d.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				switch t := ts.Type.(type) {
				case *ast.StructType:
					if idx.structs[pf.relPkg] == nil {
						idx.structs[pf.relPkg] = make(map[string]map[string]structFieldType)
					}
					fields := make(map[string]structFieldType)
					for _, fld := range t.Fields.List {
						ft, ok := resolveExprType(fld.Type, pf)
						if !ok {
							continue
						}
						for _, name := range fld.Names {
							fields[name.Name] = ft
						}
					}
					idx.structs[pf.relPkg][ts.Name.Name] = fields
				case *ast.InterfaceType:
					if idx.interfaces[pf.relPkg] == nil {
						idx.interfaces[pf.relPkg] = make(map[string]*goInterfaceDef)
					}
					idef := &goInterfaceDef{
						relPkg:  pf.relPkg,
						pkgName: pf.pkgName,
						name:    ts.Name.Name,
						methods: make(map[string]goInterfaceMethod),
					}
					for _, fld := range t.Methods.List {
						if len(fld.Names) == 0 {
							if emb, ok := resolveExprType(fld.Type, pf); ok {
								idef.embedded = append(idef.embedded, emb)
							}
							continue
						}
						for _, name := range fld.Names {
							idef.methods[name.Name] = goInterfaceMethod{
								relPkg:    pf.relPkg,
								pkgName:   pf.pkgName,
								ifaceName: ts.Name.Name,
								method:    name.Name,
								file:      pf.relPath,
								line:      pf.fset.Position(name.Pos()).Line,
							}
						}
					}
					idx.interfaces[pf.relPkg][ts.Name.Name] = idef
				}
			}
		case *ast.FuncDecl:
			recvType, recvPtr := extractReceiverType(d.Recv)
			var retType *structFieldType
			if d.Type.Results != nil && len(d.Type.Results.List) > 0 {
				if rt, ok := resolveExprType(d.Type.Results.List[0].Type, pf); ok {
					retType = &rt
				}
			}
			fn := &goFuncDecl{
				relPkg:     pf.relPkg,
				pkgName:    pf.pkgName,
				recvType:   recvType,
				recvPtr:    recvPtr,
				name:       d.Name.Name,
				file:       pf.relPath,
				line:       pf.fset.Position(d.Pos()).Line,
				endLine:    pf.fset.Position(d.End()).Line,
				decl:       d,
				parsedFile: pf,
				returnType: retType,
			}
			idx.funcs = append(idx.funcs, fn)
			idx.indexRoutesInFunc(pf, d)
		}
	}
}

func (idx *goTraceIndex) indexRoutesInFunc(pf *parsedGoFile, fn *ast.FuncDecl) {
	if fn.Body == nil {
		return
	}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		// 1. chi-style: r.Get("/specs/{slug}", func(...) { handleGetSpecHTML(...) })
		if method := chiMethodFromSelector(sel.Sel.Name); method != "" && len(call.Args) >= 2 {
			if routePath, ok := stringLitValue(call.Args[0]); ok {
				handlerName := extractHandlerNameFromArg(call.Args[1])
				idx.routes = append(idx.routes, goRouteReg{
					method:      method,
					path:        routePath,
					handlerName: handlerName,
					relPkg:      pf.relPkg,
					file:        pf.relPath,
					line:        pf.fset.Position(call.Pos()).Line,
				})
			}
			return true
		}
		// 2. huma.Register(api, huma.Operation{Method: ..., Path: ...}, handler)
		if sel.Sel.Name == "Register" && len(call.Args) >= 3 {
			if method, routePath, ok := extractHumaOperation(call.Args[1]); ok {
				handlerName := extractHandlerNameFromArg(call.Args[2])
				if handlerName == "" {
					handlerName = fn.Name.Name
				}
				idx.routes = append(idx.routes, goRouteReg{
					method:      method,
					path:        routePath,
					handlerName: handlerName,
					relPkg:      pf.relPkg,
					file:        pf.relPath,
					line:        pf.fset.Position(call.Pos()).Line,
				})
			}
		}
		return true
	})
}

func (idx *goTraceIndex) indexDIWirings(pf *parsedGoFile) {
	for _, decl := range pf.astFile.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		// Собираем локальные конструкторы вида: pgStore := store.NewPGStore(...) или v := &store.PGStore{}
		localVars := make(map[string]resolvedConcrete)
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			assign, ok := n.(*ast.AssignStmt)
			if !ok || len(assign.Lhs) == 0 || len(assign.Rhs) == 0 {
				return true
			}
			ident, ok := assign.Lhs[0].(*ast.Ident)
			if !ok {
				return true
			}
			if b, found := idx.resolveRHSConcreteType(pf, assign.Rhs[0]); found {
				localVars[ident.Name] = b
			}
			return true
		})

		// Ищем композитные литералы структур зависимостей: api.Dependencies{Repo: pgStore}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			cl, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			stType, ok := resolveExprType(cl.Type, pf)
			if !ok {
				return true
			}
			for _, elt := range cl.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				keyIdent, ok := kv.Key.(*ast.Ident)
				if !ok {
					continue
				}
				var vb resolvedConcrete
				var varName string
				var matched bool
				if valIdent, ok := kv.Value.(*ast.Ident); ok {
					varName = valIdent.Name
					vb, matched = localVars[valIdent.Name]
				} else if direct, ok := idx.resolveRHSConcreteType(pf, kv.Value); ok {
					vb = direct
					matched = true
				}
				if !matched {
					continue
				}
				idx.wirings = append(idx.wirings, goDIWiring{
					targetStructPkg:  stType.relPkg,
					targetStructName: stType.typeName,
					fieldName:        keyIdent.Name,
					varName:          varName,
					constructorCall:  vb.constructorCall,
					concretePkg:      vb.concretePkg,
					concreteType:     vb.concreteType,
					concretePtr:      vb.concretePtr,
					file:             pf.relPath,
					line:             pf.fset.Position(kv.Pos()).Line,
					entrypointPkg:    pf.relPkg,
				})
			}
			return true
		})
	}
}

type resolvedConcrete struct {
	concretePkg     string
	concreteType    string
	concretePtr     bool
	constructorCall string
}

func (idx *goTraceIndex) resolveRHSConcreteType(pf *parsedGoFile, expr ast.Expr) (resolvedConcrete, bool) {
	switch e := expr.(type) {
	case *ast.CallExpr:
		if sel, ok := e.Fun.(*ast.SelectorExpr); ok {
			if pkgIdent, ok := sel.X.(*ast.Ident); ok {
				if targetPkg, ok := pf.imports[pkgIdent.Name]; ok {
					ctor := idx.findFuncInPkg(targetPkg, sel.Sel.Name)
					if ctor != nil && ctor.returnType != nil {
						isPtr := false
						if ctor.decl.Type.Results != nil && len(ctor.decl.Type.Results.List) > 0 {
							_, isPtr = ctor.decl.Type.Results.List[0].Type.(*ast.StarExpr)
						}
						return resolvedConcrete{
							concretePkg:     ctor.returnType.relPkg,
							concreteType:    ctor.returnType.typeName,
							concretePtr:     isPtr,
							constructorCall: pkgIdent.Name + "." + sel.Sel.Name,
						}, true
					}
				}
			}
		}
	case *ast.UnaryExpr:
		if e.Op == token.AND {
			if cl, ok := e.X.(*ast.CompositeLit); ok {
				if ft, ok := resolveExprType(cl.Type, pf); ok {
					return resolvedConcrete{
						concretePkg:     ft.relPkg,
						concreteType:    ft.typeName,
						concretePtr:     true,
						constructorCall: "&" + ft.typeName + "{}",
					}, true
				}
			}
		}
	}
	return resolvedConcrete{}, false
}

func (idx *goTraceIndex) findRoute(method, routePath string) *goRouteReg {
	for i := range idx.routes {
		r := &idx.routes[i]
		if strings.EqualFold(r.method, method) && r.path == routePath {
			return r
		}
	}
	return nil
}

func (idx *goTraceIndex) findFuncInPkg(relPkg, name string) *goFuncDecl {
	for _, fn := range idx.funcs {
		if fn.relPkg == relPkg && fn.recvType == "" && fn.name == name {
			return fn
		}
	}
	return nil
}

func (idx *goTraceIndex) findMethodInPkg(relPkg, recvType, methodName string) *goFuncDecl {
	for _, fn := range idx.funcs {
		if fn.relPkg == relPkg && fn.recvType == recvType && fn.name == methodName {
			return fn
		}
	}
	return nil
}

func (idx *goTraceIndex) findSymbolFunc(rawSymbol string) *goFuncDecl {
	sym := strings.TrimSpace(rawSymbol)
	if sym == "" {
		return nil
	}
	// Нормализуем варианты вроде "(*store.PGStore).GetSpecByRepoSlug", "(*PGStore).GetSpecByRepoSlug", "PGStore.GetSpecByRepoSlug".
	cleaned := strings.NewReplacer("(*", "", "(", "", ")", "", "*", "").Replace(sym)
	for _, fn := range idx.funcs {
		if fn.name == sym || fn.displaySymbol() == sym {
			return fn
		}
		if fn.recvType != "" {
			if fn.recvType+"."+fn.name == cleaned || fn.pkgName+"."+fn.recvType+"."+fn.name == cleaned {
				return fn
			}
		}
		if fn.pkgName+"."+fn.name == cleaned {
			return fn
		}
	}
	return nil
}

func (idx *goTraceIndex) findInterfaceMethod(relPkg, ifaceName, methodName string, visited map[string]bool) *goInterfaceMethod {
	key := relPkg + "." + ifaceName
	if visited[key] {
		return nil
	}
	visited[key] = true
	pkgIfaces := idx.interfaces[relPkg]
	if pkgIfaces == nil {
		return nil
	}
	idef := pkgIfaces[ifaceName]
	if idef == nil {
		return nil
	}
	if m, ok := idef.methods[methodName]; ok {
		return &m
	}
	for _, emb := range idef.embedded {
		if m := idx.findInterfaceMethod(emb.relPkg, emb.typeName, methodName, visited); m != nil {
			return m
		}
	}
	return nil
}

func (idx *goTraceIndex) findInterfaceMethodByName(rawSymbol string) *goInterfaceMethod {
	sym := strings.TrimSpace(rawSymbol)
	var matches []goInterfaceMethod
	for _, pkgIfaces := range idx.interfaces {
		for _, idef := range pkgIfaces {
			for _, m := range idef.methods {
				if m.method == sym || m.ifaceName+"."+m.method == sym || m.displaySymbol() == sym {
					matches = append(matches, m)
				}
			}
		}
	}
	if len(matches) == 0 {
		return nil
	}
	slices.SortFunc(matches, func(a, b goInterfaceMethod) int {
		if c := cmp.Compare(a.file, b.file); c != 0 {
			return c
		}
		return cmp.Compare(a.line, b.line)
	})
	return &matches[0]
}

func (idx *goTraceIndex) matchInFile(pf *parsedGoFile, line int, symbol, repoID, gitRev string) *C4TraceNode {
	if symbol != "" {
		cleaned := strings.NewReplacer("(*", "", "(", "", ")", "", "*", "").Replace(symbol)
		for _, fn := range idx.funcs {
			if fn.file != pf.relPath {
				continue
			}
			if fn.name == symbol || fn.displaySymbol() == symbol ||
				(fn.recvType != "" && (fn.recvType+"."+fn.name == cleaned || fn.pkgName+"."+fn.recvType+"."+fn.name == cleaned)) {
				return &C4TraceNode{
					ID:     fmt.Sprintf("c4:%s:%s", fn.file, fn.displaySymbol()),
					Level:  "C4",
					Kind:   fn.nodeKind(),
					Label:  fn.displaySymbol(),
					RepoID: repoID,
					File:   fn.file,
					Line:   fn.line,
					Symbol: fn.displaySymbol(),
					GitRev: gitRev,
				}
			}
		}
		if pkgIfaces := idx.interfaces[pf.relPkg]; pkgIfaces != nil {
			for _, idef := range pkgIfaces {
				for _, m := range idef.methods {
					if m.file == pf.relPath && (m.method == symbol || m.ifaceName+"."+m.method == cleaned || m.displaySymbol() == symbol) {
						sym := m.displaySymbol()
						return &C4TraceNode{
							ID:     fmt.Sprintf("c4:%s:%s", m.file, sym),
							Level:  "C4",
							Kind:   "interface_method",
							Label:  sym,
							RepoID: repoID,
							File:   m.file,
							Line:   m.line,
							Symbol: sym,
							GitRev: gitRev,
						}
					}
				}
			}
		}
		return nil
	}
	if line > 0 {
		for _, fn := range idx.funcs {
			if fn.file == pf.relPath && line >= fn.line && line <= fn.endLine {
				return &C4TraceNode{
					ID:     fmt.Sprintf("c4:%s:%s", fn.file, fn.displaySymbol()),
					Level:  "C4",
					Kind:   fn.nodeKind(),
					Label:  fn.displaySymbol(),
					RepoID: repoID,
					File:   fn.file,
					Line:   fn.line,
					Symbol: fn.displaySymbol(),
					GitRev: gitRev,
				}
			}
		}
	}
	return &C4TraceNode{
		ID:     "c4:" + pf.relPath,
		Level:  "C4",
		Kind:   "file",
		Label:  pf.relPath,
		RepoID: repoID,
		File:   pf.relPath,
		Line:   max(line, 1),
		Symbol: pf.pkgName,
		GitRev: gitRev,
	}
}

// --- Ownership & Container Usage Resolution ---

type componentOwnership struct {
	declared    bool
	containerID string
	note        string
	usedBy      []ContainerUsage
}

func (idx *goTraceIndex) resolveOwnership(m *ArchitectureManifest, comp C3Component) componentOwnership {
	if cid := strings.TrimSpace(comp.ContainerID); cid != "" {
		return componentOwnership{
			declared:    true,
			containerID: cid,
		}
	}

	// Принадлежность не объявлена: честно вычисляем, какие C2-контейнеры используют компонент по коду.
	usedBy := idx.findContainersUsingComponent(m, comp.ID)
	return componentOwnership{
		declared: false,
		note:     UndeclaredOwnershipLabel,
		usedBy:   usedBy,
	}
}

func (idx *goTraceIndex) findContainersUsingComponent(m *ArchitectureManifest, targetCompID string) []ContainerUsage {
	// Сопоставляем C2-контейнеры с точками входа cmd/* (без подмены владения).
	type entrySeed struct {
		containerID string
		compID      string
		pkgs        []string
	}
	var seeds []entrySeed
	for _, c2 := range m.Containers {
		for _, comp := range m.Components {
			if !componentMatchesContainerEntrypoint(c2, comp) {
				continue
			}
			var matchedPkgs []string
			for pkg := range idx.pkgNames {
				if componentMatchesPkg(comp, pkg) {
					matchedPkgs = append(matchedPkgs, pkg)
				}
			}
			slices.Sort(matchedPkgs)
			if len(matchedPkgs) > 0 {
				seeds = append(seeds, entrySeed{containerID: c2.ID, compID: comp.ID, pkgs: matchedPkgs})
			}
		}
	}

	// Строим карту pkg -> componentID для всех распарсенных пакетов.
	pkgToComp := make(map[string]string, len(idx.pkgNames))
	for pkg := range idx.pkgNames {
		if c, ok := findComponentForPkg(m, pkg); ok {
			pkgToComp[pkg] = c.ID
		}
	}

	byContainer := make(map[string]ContainerUsage)
	for _, seed := range seeds {
		if seed.compID == targetCompID {
			if _, exists := byContainer[seed.containerID]; !exists {
				byContainer[seed.containerID] = ContainerUsage{
					ContainerID:  seed.containerID,
					EvidenceKind: EdgeEvidenceManifestDeclaration,
					ViaComponent: seed.compID,
					GitRev:       idx.gitRev,
					Basis:        fmt.Sprintf("точка входа %s соответствует контейнеру %s", seed.compID, seed.containerID),
				}
			}
			continue
		}
		// BFS по реальным Go AST импортам от пакетов точки входа контейнера.
		type bfsItem struct {
			pkg       string
			firstFile string
			firstLine int
			viaComp   string
			hops      int
		}
		visited := make(map[string]bool)
		var queue []bfsItem
		for _, sp := range seed.pkgs {
			visited[sp] = true
			queue = append(queue, bfsItem{pkg: sp, viaComp: seed.compID, hops: 0})
		}
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			edges := idx.pkgImports[cur.pkg]
			for _, ie := range edges {
				dstComp := pkgToComp[ie.toPkg]
				firstFile, firstLine := cur.firstFile, cur.firstLine
				if cur.hops == 0 {
					firstFile = ie.file
					firstLine = ie.line
				}
				if dstComp == targetCompID {
					basis := fmt.Sprintf("импортируется из %s:%d (компонент %s)", ie.file, ie.line, pkgToComp[ie.fromPkg])
					if cur.hops > 0 {
						basis = fmt.Sprintf("транзитивно используется через %s (импорт в %s:%d)", cur.viaComp, firstFile, firstLine)
					}
					if _, exists := byContainer[seed.containerID]; !exists {
						byContainer[seed.containerID] = ContainerUsage{
							ContainerID:  seed.containerID,
							EvidenceKind: EdgeEvidenceCodeSymbol,
							ViaComponent: seed.compID,
							SourceFile:   firstFile,
							Line:         firstLine,
							GitRev:       idx.gitRev,
							Basis:        basis,
						}
					}
					queue = nil
					break
				}
				if !visited[ie.toPkg] {
					visited[ie.toPkg] = true
					nextVia := cur.viaComp
					if cur.hops == 0 && dstComp != "" {
						nextVia = dstComp
					}
					queue = append(queue, bfsItem{
						pkg:       ie.toPkg,
						firstFile: firstFile,
						firstLine: firstLine,
						viaComp:   nextVia,
						hops:      cur.hops + 1,
					})
				}
			}
		}
	}

	out := make([]ContainerUsage, 0, len(byContainer))
	for _, u := range byContainer {
		out = append(out, u)
	}
	slices.SortFunc(out, func(a, b ContainerUsage) int {
		return cmp.Compare(a.ContainerID, b.ContainerID)
	})
	return out
}

func componentMatchesContainerEntrypoint(c2 C2Container, comp C3Component) bool {
	if strings.TrimSpace(comp.ContainerID) != "" {
		return strings.TrimSpace(comp.ContainerID) == c2.ID
	}
	isCmd := false
	for _, p := range comp.Packages {
		if strings.HasPrefix(strings.TrimSpace(p), "cmd/") {
			isCmd = true
			break
		}
	}
	if !isCmd {
		return false
	}
	if comp.ID == c2.ID || comp.ID == "cmd-"+c2.ID {
		return true
	}
	c2DescLower := strings.ToLower(c2.Description)
	compDescLower := strings.ToLower(comp.Description)
	if titlePrefix, _, ok := strings.Cut(c2DescLower, "--"); ok {
		titlePrefix = strings.TrimSpace(titlePrefix)
		if len(titlePrefix) >= 3 && strings.Contains(compDescLower, titlePrefix) {
			return true
		}
	}
	for _, p := range comp.Packages {
		cleanP := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(p), "/..."))
		if cleanP != "" && strings.Contains(c2DescLower, cleanP) {
			return true
		}
	}
	return false
}

// --- Trace Graph Builder ---

type traceGraphBuilder struct {
	manifest *ArchitectureManifest
	gitRev   string
	idx      *goTraceIndex
	nodes    []C4TraceNode
	nodeSeen map[string]bool
	edges    []C4TraceEdge
	edgeSeen map[string]bool
	diags    []TraceDiagnostic
	diagSeen map[string]bool
}

func newTraceGraphBuilder(m *ArchitectureManifest, gitRev string, idx *goTraceIndex) *traceGraphBuilder {
	return &traceGraphBuilder{
		manifest: m,
		gitRev:   gitRev,
		idx:      idx,
		nodeSeen: make(map[string]bool),
		edgeSeen: make(map[string]bool),
		diagSeen: make(map[string]bool),
	}
}

func (g *traceGraphBuilder) addNode(n C4TraceNode) {
	if g.nodeSeen[n.ID] {
		return
	}
	g.nodeSeen[n.ID] = true
	g.nodes = append(g.nodes, n)
}

func (g *traceGraphBuilder) addEdge(e C4TraceEdge) {
	key := fmt.Sprintf("%s|%s|%s|%s|%s|%d", e.From, e.To, e.Relation, e.Evidence.Kind, e.Evidence.File, e.Evidence.Line)
	if g.edgeSeen[key] {
		return
	}
	g.edgeSeen[key] = true
	g.edges = append(g.edges, e)
}

func (g *traceGraphBuilder) addDiag(d TraceDiagnostic) {
	key := d.Code + "|" + d.Target
	if g.diagSeen[key] {
		return
	}
	g.diagSeen[key] = true
	g.diags = append(g.diags, d)
}

func (g *traceGraphBuilder) addC1System() string {
	sysName := strings.TrimSpace(g.manifest.C1.System)
	if sysName == "" {
		sysName = strings.TrimSpace(g.manifest.DisplayName)
	}
	if sysName == "" {
		sysName = g.manifest.RepoID
	}
	id := "c1:" + sysName
	g.addNode(C4TraceNode{
		ID:     id,
		Level:  "C1",
		Kind:   "system",
		Label:  sysName,
		RepoID: g.manifest.RepoID,
		GitRev: g.gitRev,
	})
	return id
}

func (g *traceGraphBuilder) addC2Container(c1ID string, c2ID string) string {
	id := "c2:" + c2ID
	g.addNode(C4TraceNode{
		ID:          id,
		Level:       "C2",
		Kind:        "container",
		Label:       c2ID,
		RepoID:      g.manifest.RepoID,
		ContainerID: c2ID,
		GitRev:      g.gitRev,
	})
	g.addEdge(C4TraceEdge{
		From:     c1ID,
		To:       id,
		Relation: "contains",
		Label:    "содержит контейнер",
		Evidence: EdgeEvidence{
			Kind:   EdgeEvidenceManifestDeclaration,
			Source: ArchitectureManifestRelPath,
			File:   ArchitectureManifestRelPath,
			GitRev: g.gitRev,
			Note:   "containers[].id=" + c2ID,
		},
	})
	return id
}

func (g *traceGraphBuilder) addC3Component(c1ID string, comp C3Component) string {
	ownership := g.idx.resolveOwnership(g.manifest, comp)
	declared := ownership.declared
	c3ID := "c3:" + comp.ID
	g.addNode(C4TraceNode{
		ID:                c3ID,
		Level:             "C3",
		Kind:              "component",
		Label:             comp.ID,
		RepoID:            g.manifest.RepoID,
		ContainerID:       ownership.containerID,
		ComponentID:       comp.ID,
		OwnershipDeclared: &declared,
		OwnershipNote:     ownership.note,
		UsedByContainers:  ownership.usedBy,
		Specs:             slices.Clone(comp.Specs),
		GitRev:            g.gitRev,
	})
	if ownership.declared {
		c2NodeID := g.addC2Container(c1ID, ownership.containerID)
		g.addEdge(C4TraceEdge{
			From:     c2NodeID,
			To:       c3ID,
			Relation: "contains",
			Label:    "содержит компонент",
			Evidence: EdgeEvidence{
				Kind:   EdgeEvidenceManifestDeclaration,
				Source: ArchitectureManifestRelPath,
				File:   ArchitectureManifestRelPath,
				GitRev: g.gitRev,
				Note:   fmt.Sprintf("component %s declares container_id=%s", comp.ID, ownership.containerID),
			},
		})
	} else {
		g.addDiag(TraceDiagnostic{
			Code:     "ownership_undeclared",
			Severity: "info",
			Target:   comp.ID,
			GitRev:   g.gitRev,
			Message:  fmt.Sprintf("У компонента %q не задан container_id: %s.", comp.ID, UndeclaredOwnershipLabel),
		})
		for _, usage := range ownership.usedBy {
			c2NodeID := g.addC2Container(c1ID, usage.ContainerID)
			g.addEdge(C4TraceEdge{
				From:     c2NodeID,
				To:       c3ID,
				Relation: "uses",
				Label:    "использует компонент (принадлежность не объявлена)",
				Evidence: EdgeEvidence{
					Kind:   usage.EvidenceKind,
					Source: usage.SourceFile,
					File:   usage.SourceFile,
					Line:   usage.Line,
					GitRev: g.gitRev,
					Note:   usage.Basis,
				},
			})
		}
	}
	return c3ID
}

func (g *traceGraphBuilder) traceHandlerFlow(routeReg *goRouteReg, handler *goFuncDecl) {
	c1ID := g.addC1System()
	comp, hasComp := findComponentForPkg(g.manifest, handler.relPkg)
	var c3ID string
	if hasComp {
		c3ID = g.addC3Component(c1ID, comp)
	}

	handlerNodeID := fmt.Sprintf("c4:%s:%s", handler.file, handler.displaySymbol())
	g.addNode(C4TraceNode{
		ID:          handlerNodeID,
		Level:       "C4",
		Kind:        handler.nodeKind(),
		Label:       handler.displaySymbol(),
		RepoID:      g.manifest.RepoID,
		ComponentID: comp.ID,
		File:        handler.file,
		Line:        handler.line,
		Symbol:      handler.displaySymbol(),
		GitRev:      g.gitRev,
	})

	if routeReg != nil {
		routeLabel := routeReg.method + " " + routeReg.path
		routeNodeID := fmt.Sprintf("c4:route:%s:%s", routeReg.method, routeReg.path)
		g.addNode(C4TraceNode{
			ID:          routeNodeID,
			Level:       "C4",
			Kind:        "route",
			Label:       routeLabel,
			RepoID:      g.manifest.RepoID,
			ComponentID: comp.ID,
			File:        routeReg.file,
			Line:        routeReg.line,
			Symbol:      routeLabel,
			GitRev:      g.gitRev,
		})
		if c3ID != "" {
			g.addEdge(C4TraceEdge{
				From:     c3ID,
				To:       routeNodeID,
				Relation: "serves",
				Label:    "обслуживает маршрут",
				Evidence: EdgeEvidence{
					Kind:   EdgeEvidenceCodeSymbol,
					Source: routeReg.file,
					File:   routeReg.file,
					Line:   routeReg.line,
					Symbol: routeLabel,
					GitRev: g.gitRev,
				},
			})
		}
		g.addEdge(C4TraceEdge{
			From:     routeNodeID,
			To:       handlerNodeID,
			Relation: "handles",
			Label:    "вызывает обработчик",
			Evidence: EdgeEvidence{
				Kind:   EdgeEvidenceCodeSymbol,
				Source: handler.file,
				File:   handler.file,
				Line:   handler.line,
				Symbol: handler.displaySymbol(),
				GitRev: g.gitRev,
				Note:   fmt.Sprintf("зарегистрирован в %s:%d", routeReg.file, routeReg.line),
			},
		})
	} else if c3ID != "" {
		g.addEdge(C4TraceEdge{
			From:     c3ID,
			To:       handlerNodeID,
			Relation: "contains",
			Label:    "содержит символ",
			Evidence: EdgeEvidence{
				Kind:   EdgeEvidenceCodeSymbol,
				Source: handler.file,
				File:   handler.file,
				Line:   handler.line,
				Symbol: handler.displaySymbol(),
				GitRev: g.gitRev,
			},
		})
	}

	// Трассируем вызовы методов через внедренные интерфейсные поля (например deps.Repo.GetSpecByRepoSlug).
	calls := g.extractInjectedInterfaceCalls(handler)
	seenTargets := make(map[string]bool)
	for _, call := range calls {
		callKey := call.ifaceMethod.displaySymbol()
		if seenTargets[callKey] {
			continue
		}
		seenTargets[callKey] = true
		g.traceInterfaceMethodChain(handlerNodeID, &call.ifaceMethod, &call)
		if hasComp {
			if dstComp, ok := findComponentForPkg(g.manifest, call.ifaceMethod.relPkg); ok && dstComp.ID != comp.ID {
				g.maybeAddAllowedImportEdge(comp, dstComp)
			}
		}
	}
}

type injectedInterfaceCall struct {
	callFile      string
	callLine      int
	callExprText  string
	depStructPkg  string
	depStructName string
	depFieldName  string
	ifacePkg      string
	ifaceTypeName string
	ifaceMethod   goInterfaceMethod
}

func (g *traceGraphBuilder) extractInjectedInterfaceCalls(fn *goFuncDecl) []injectedInterfaceCall {
	if fn == nil || fn.decl == nil || fn.decl.Body == nil || fn.decl.Type.Params == nil {
		return nil
	}
	// Собираем параметры функции и их типы структур в этом пакете (например deps Dependencies).
	paramStructs := make(map[string]structFieldType)
	for _, param := range fn.decl.Type.Params.List {
		ft, ok := resolveExprType(param.Type, fn.parsedFile)
		if !ok {
			continue
		}
		for _, name := range param.Names {
			paramStructs[name.Name] = ft
		}
	}

	var out []injectedInterfaceCall
	ast.Inspect(fn.decl.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		outerSel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		innerSel, ok := outerSel.X.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		rootIdent, ok := innerSel.X.(*ast.Ident)
		if !ok {
			return true
		}
		depStruct, ok := paramStructs[rootIdent.Name]
		if !ok {
			return true
		}
		pkgStructs := g.idx.structs[depStruct.relPkg]
		if pkgStructs == nil {
			return true
		}
		fields := pkgStructs[depStruct.typeName]
		if fields == nil {
			return true
		}
		fieldType, ok := fields[innerSel.Sel.Name]
		if !ok {
			return true
		}
		methodName := outerSel.Sel.Name
		ifaceMethod := g.idx.findInterfaceMethod(fieldType.relPkg, fieldType.typeName, methodName, make(map[string]bool))
		if ifaceMethod == nil {
			return true
		}
		out = append(out, injectedInterfaceCall{
			callFile:      fn.file,
			callLine:      fn.parsedFile.fset.Position(call.Pos()).Line,
			callExprText:  fmt.Sprintf("%s.%s.%s", rootIdent.Name, innerSel.Sel.Name, methodName),
			depStructPkg:  depStruct.relPkg,
			depStructName: depStruct.typeName,
			depFieldName:  innerSel.Sel.Name,
			ifacePkg:      fieldType.relPkg,
			ifaceTypeName: fieldType.typeName,
			ifaceMethod:   *ifaceMethod,
		})
		return true
	})

	slices.SortFunc(out, func(a, b injectedInterfaceCall) int {
		if c := cmp.Compare(a.callLine, b.callLine); c != 0 {
			return c
		}
		return cmp.Compare(a.callExprText, b.callExprText)
	})
	return out
}

func (g *traceGraphBuilder) traceInterfaceMethodChain(callerNodeID string, ifaceMethod *goInterfaceMethod, call *injectedInterfaceCall) {
	c1ID := g.addC1System()
	dstComp, hasDstComp := findComponentForPkg(g.manifest, ifaceMethod.relPkg)
	var dstC3ID string
	if hasDstComp {
		dstC3ID = g.addC3Component(c1ID, dstComp)
	}

	ifaceSym := ifaceMethod.displaySymbol()
	ifaceNodeID := fmt.Sprintf("c4:iface:%s:%s", ifaceMethod.file, ifaceSym)
	g.addNode(C4TraceNode{
		ID:          ifaceNodeID,
		Level:       "C4",
		Kind:        "interface_method",
		Label:       ifaceSym,
		RepoID:      g.manifest.RepoID,
		ComponentID: dstComp.ID,
		File:        ifaceMethod.file,
		Line:        ifaceMethod.line,
		Symbol:      ifaceSym,
		GitRev:      g.gitRev,
	})

	if callerNodeID != "" && call != nil {
		ifaceTypeLabel := g.idx.pkgNames[call.ifacePkg] + "." + call.ifaceTypeName
		g.addEdge(C4TraceEdge{
			From:     callerNodeID,
			To:       ifaceNodeID,
			Relation: "calls_interface",
			Label:    "вызывает метод интерфейса",
			Evidence: EdgeEvidence{
				Kind:          EdgeEvidenceCodeSymbol,
				Source:        call.callFile,
				File:          call.callFile,
				Line:          call.callLine,
				Symbol:        call.callExprText,
				InterfaceType: ifaceTypeLabel,
				GitRev:        g.gitRev,
				Note:          fmt.Sprintf("интерфейс объявлен в %s:%d", ifaceMethod.file, ifaceMethod.line),
			},
		})
	}

	// Ищем явную DI-привязку реализации интерфейса при запуске (cmd/*).
	var matchedWirings []goDIWiring
	for _, w := range g.idx.wirings {
		if call != nil {
			if w.targetStructPkg == call.depStructPkg && w.targetStructName == call.depStructName && w.fieldName == call.depFieldName {
				matchedWirings = append(matchedWirings, w)
			}
		} else if w.concretePkg == ifaceMethod.relPkg {
			matchedWirings = append(matchedWirings, w)
		}
	}

	if len(matchedWirings) == 0 {
		g.addDiag(TraceDiagnostic{
			Code:     "di_wiring_not_found",
			Severity: "warning",
			Target:   ifaceSym,
			GitRev:   g.gitRev,
			Message:  fmt.Sprintf("Явная DI-привязка реализации для %s не найдена в точках входа cmd/.", ifaceSym),
		})
		return
	}

	for _, w := range matchedWirings {
		concreteLabel := w.formattedConcreteType(g.idx.pkgNames)
		diSymbol := fmt.Sprintf("%s.%s = %s (%s)", w.targetStructName, w.fieldName, w.varName, w.constructorCall)
		diNodeID := fmt.Sprintf("c4:di:%s:%d:%s", w.file, w.line, w.fieldName)
		g.addNode(C4TraceNode{
			ID:     diNodeID,
			Level:  "C4",
			Kind:   "di_binding",
			Label:  diSymbol,
			RepoID: g.manifest.RepoID,
			File:   w.file,
			Line:   w.line,
			Symbol: diSymbol,
			GitRev: g.gitRev,
		})

		ifaceTypeLabel := ifaceMethod.pkgName + "." + ifaceMethod.ifaceName
		if call != nil {
			ifaceTypeLabel = g.idx.pkgNames[call.ifacePkg] + "." + call.ifaceTypeName
		}
		g.addEdge(C4TraceEdge{
			From:     ifaceNodeID,
			To:       diNodeID,
			Relation: "wired_by",
			Label:    "привязан при запуске (DI)",
			Evidence: EdgeEvidence{
				Kind:          EdgeEvidenceDIWiring,
				Source:        w.file,
				File:          w.file,
				Line:          w.line,
				Symbol:        diSymbol,
				InterfaceType: ifaceTypeLabel,
				ConcreteType:  concreteLabel,
				GitRev:        g.gitRev,
			},
		})

		if impl := g.idx.findMethodInPkg(w.concretePkg, w.concreteType, ifaceMethod.method); impl != nil {
			implSym := impl.displaySymbol()
			implNodeID := fmt.Sprintf("c4:impl:%s:%s", impl.file, implSym)
			g.addNode(C4TraceNode{
				ID:          implNodeID,
				Level:       "C4",
				Kind:        "concrete_method",
				Label:       implSym,
				RepoID:      g.manifest.RepoID,
				ComponentID: dstComp.ID,
				File:        impl.file,
				Line:        impl.line,
				Symbol:      implSym,
				GitRev:      g.gitRev,
			})
			g.addEdge(C4TraceEdge{
				From:     diNodeID,
				To:       implNodeID,
				Relation: "implemented_by",
				Label:    "реализован методом",
				Evidence: EdgeEvidence{
					Kind:         EdgeEvidenceCodeSymbol,
					Source:       impl.file,
					File:         impl.file,
					Line:         impl.line,
					Symbol:       implSym,
					ConcreteType: concreteLabel,
					GitRev:       g.gitRev,
				},
			})
			if dstC3ID != "" {
				g.addEdge(C4TraceEdge{
					From:     dstC3ID,
					To:       implNodeID,
					Relation: "contains",
					Label:    "содержит реализацию",
					Evidence: EdgeEvidence{
						Kind:   EdgeEvidenceCodeSymbol,
						Source: impl.file,
						File:   impl.file,
						Line:   impl.line,
						Symbol: implSym,
						GitRev: g.gitRev,
					},
				})
			}
		}
	}
}

func (g *traceGraphBuilder) maybeAddAllowedImportEdge(srcComp, dstComp C3Component) {
	if !slices.Contains(srcComp.AllowedImports, dstComp.ID) {
		return
	}
	g.addEdge(C4TraceEdge{
		From:     "c3:" + srcComp.ID,
		To:       "c3:" + dstComp.ID,
		Relation: "allowed_import",
		Label:    "разрешено импортировать (манифест)",
		Evidence: EdgeEvidence{
			Kind:   EdgeEvidenceAllowedImport,
			Source: ArchitectureManifestRelPath,
			File:   ArchitectureManifestRelPath,
			GitRev: g.gitRev,
			Note:   "Разрешенный импорт C3 -> C3 в openspec/architecture.yaml; сам по себе не доказывает вызов при конкретном запросе.",
		},
	})
}

func (g *traceGraphBuilder) build() ([]C4TraceNode, []C4TraceEdge, []TraceDiagnostic) {
	return g.nodes, g.edges, g.diags
}

// --- AST & Manifest Helpers ---

func findComponentForPkg(m *ArchitectureManifest, relPkg string) (C3Component, bool) {
	if m == nil {
		return C3Component{}, false
	}
	for _, comp := range m.Components {
		if componentMatchesPkg(comp, relPkg) {
			return comp, true
		}
	}
	return C3Component{}, false
}

func resolveExprType(expr ast.Expr, pf *parsedGoFile) (structFieldType, bool) {
	switch t := expr.(type) {
	case *ast.StarExpr:
		return resolveExprType(t.X, pf)
	case *ast.Ident:
		return structFieldType{relPkg: pf.relPkg, typeName: t.Name}, true
	case *ast.SelectorExpr:
		if pkgIdent, ok := t.X.(*ast.Ident); ok {
			if targetPkg, ok := pf.imports[pkgIdent.Name]; ok {
				return structFieldType{relPkg: targetPkg, typeName: t.Sel.Name}, true
			}
		}
	}
	return structFieldType{}, false
}

func extractReceiverType(recv *ast.FieldList) (string, bool) {
	if recv == nil || len(recv.List) == 0 {
		return "", false
	}
	switch t := recv.List[0].Type.(type) {
	case *ast.StarExpr:
		if id, ok := t.X.(*ast.Ident); ok {
			return id.Name, true
		}
	case *ast.Ident:
		return t.Name, false
	}
	return "", false
}

func chiMethodFromSelector(sel string) string {
	switch sel {
	case "Get":
		return "GET"
	case "Post":
		return "POST"
	case "Put":
		return "PUT"
	case "Patch":
		return "PATCH"
	case "Delete":
		return "DELETE"
	case "Head":
		return "HEAD"
	default:
		return ""
	}
}

func stringLitValue(expr ast.Expr) (string, bool) {
	bl, ok := expr.(*ast.BasicLit)
	if !ok || bl.Kind != token.STRING {
		return "", false
	}
	val, err := strconv.Unquote(bl.Value)
	if err != nil {
		return "", false
	}
	return val, true
}

func extractHandlerNameFromArg(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.CallExpr:
		if id, ok := e.Fun.(*ast.Ident); ok {
			return id.Name
		}
	case *ast.FuncLit:
		if e.Body == nil {
			return ""
		}
		var found string
		ast.Inspect(e.Body, func(n ast.Node) bool {
			if found != "" {
				return false
			}
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if id, ok := call.Fun.(*ast.Ident); ok {
				found = id.Name
				return false
			}
			return true
		})
		return found
	}
	return ""
}

func extractHumaOperation(expr ast.Expr) (string, string, bool) {
	cl, ok := expr.(*ast.CompositeLit)
	if !ok {
		return "", "", false
	}
	var method, routePath string
	for _, elt := range cl.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		switch key.Name {
		case "Path":
			if v, ok := stringLitValue(kv.Value); ok {
				routePath = v
			}
		case "Method":
			if v, ok := stringLitValue(kv.Value); ok {
				method = strings.ToUpper(v)
			} else if sel, ok := kv.Value.(*ast.SelectorExpr); ok {
				method = strings.ToUpper(strings.TrimPrefix(sel.Sel.Name, "Method"))
			}
		}
	}
	if method == "" || routePath == "" {
		return "", "", false
	}
	return method, routePath, true
}

func parseRouteQuery(raw string) (string, string) {
	trimmed := strings.TrimSpace(raw)
	fields := strings.Fields(trimmed)
	if len(fields) >= 2 {
		return strings.ToUpper(fields[0]), fields[1]
	}
	return "GET", trimmed
}

func hasErrorDiagnostic(diags []TraceDiagnostic) bool {
	for _, d := range diags {
		if d.Severity == "error" || d.Code == "di_wiring_not_found" {
			return true
		}
	}
	return false
}
