package openspec

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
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
		var routeDiag *TraceDiagnostic
		routeReg, handlerDecl, routeDiag = resolveRouteEntry(idx, route, snap.gitRev)
		if routeDiag != nil {
			res.Status = TraceStatusNotFound
			res.Diagnostics = append(res.Diagnostics, *routeDiag)
			return res, nil
		}
	}

	if symbol != "" && handlerDecl == nil {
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

func resolveRouteEntry(idx *goTraceIndex, route, gitRev string) (*goRouteReg, *goFuncDecl, *TraceDiagnostic) {
	method, routePath := parseRouteQuery(route)
	routeReg := idx.findRoute(method, routePath)
	if routeReg == nil {
		return nil, nil, &TraceDiagnostic{
			Code:     "route_not_found",
			Severity: "error",
			Target:   route,
			GitRev:   gitRev,
			Message:  fmt.Sprintf("Маршрут %q не найден в Go AST ревизии %s.", route, shortRev(gitRev)),
		}
	}
	var handlerDecl *goFuncDecl
	if routeReg.handlerName != "" {
		handlerDecl = idx.findFuncInPkg(routeReg.relPkg, routeReg.handlerName)
	}
	if handlerDecl == nil {
		return nil, nil, &TraceDiagnostic{
			Code:     "symbol_not_found",
			Severity: "error",
			Target:   routeReg.handlerName,
			GitRev:   gitRev,
			Message:  fmt.Sprintf("Обработчик %q маршрута %q не найден в ревизии %s.", routeReg.handlerName, route, shortRev(gitRev)),
		}
	}
	return routeReg, handlerDecl, nil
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
	matchNode, matchRelPkg, matchDiag := resolveReverseMatch(idx, snap, file, symbol, req.Line)
	if matchDiag != nil {
		res.Status = TraceStatusNotFound
		res.Diagnostics = append(res.Diagnostics, *matchDiag)
		return res, nil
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
	res.Component = &C4ReverseComponent{
		ID:                comp.ID,
		Description:       comp.Description,
		Packages:          slices.Clone(comp.Packages),
		Specs:             slices.Clone(comp.Specs),
		ContainerID:       ownership.containerID,
		OwnershipDeclared: ownership.declared,
		OwnershipNote:     ownership.note,
		UsedByContainers:  ownership.usedBy,
	}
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
	res.Containers = collectReverseContainers(snap.manifest, ownership)
	return res, nil
}

func resolveReverseMatch(idx *goTraceIndex, snap *traceSnapshot, file, symbol string, line int) (*C4TraceNode, string, *TraceDiagnostic) {
	if file != "" {
		pf, ok := idx.filesByPath[file]
		if !ok {
			return nil, "", &TraceDiagnostic{
				Code:     "file_not_found",
				Severity: "error",
				Target:   file,
				GitRev:   snap.gitRev,
				Message:  fmt.Sprintf("Файл %q не найден в ревизии %s.", file, shortRev(snap.gitRev)),
			}
		}
		matchNode := idx.matchInFile(pf, line, symbol, snap.manifest.RepoID, snap.gitRev)
		if matchNode == nil {
			return nil, "", &TraceDiagnostic{
				Code:     "symbol_not_found",
				Severity: "error",
				Target:   symbol,
				GitRev:   snap.gitRev,
				Message:  fmt.Sprintf("Символ %q не найден в файле %q ревизии %s.", symbol, file, shortRev(snap.gitRev)),
			}
		}
		return matchNode, pf.relPkg, nil
	}

	if fn := idx.findSymbolFunc(symbol); fn != nil {
		return &C4TraceNode{
			ID:     fmt.Sprintf("c4:%s:%s", fn.file, fn.displaySymbol()),
			Level:  "C4",
			Kind:   fn.nodeKind(),
			Label:  fn.displaySymbol(),
			RepoID: snap.manifest.RepoID,
			File:   fn.file,
			Line:   fn.line,
			Symbol: fn.displaySymbol(),
			GitRev: snap.gitRev,
		}, fn.relPkg, nil
	}
	if iface := idx.findInterfaceMethodByName(symbol); iface != nil {
		sym := iface.displaySymbol()
		return &C4TraceNode{
			ID:     fmt.Sprintf("c4:%s:%s", iface.file, sym),
			Level:  "C4",
			Kind:   "interface_method",
			Label:  sym,
			RepoID: snap.manifest.RepoID,
			File:   iface.file,
			Line:   iface.line,
			Symbol: sym,
			GitRev: snap.gitRev,
		}, iface.relPkg, nil
	}
	return nil, "", &TraceDiagnostic{
		Code:     "symbol_not_found",
		Severity: "error",
		Target:   symbol,
		GitRev:   snap.gitRev,
		Message:  fmt.Sprintf("Символ %q не найден в Go AST ревизии %s.", symbol, shortRev(snap.gitRev)),
	}
}

func collectReverseContainers(manifest *ArchitectureManifest, ownership componentOwnership) []C2Container {
	containerIDs := make(map[string]bool)
	if ownership.containerID != "" {
		containerIDs[ownership.containerID] = true
	}
	for _, u := range ownership.usedBy {
		containerIDs[u.ContainerID] = true
	}
	var out []C2Container
	for _, c2 := range manifest.Containers {
		if containerIDs[c2.ID] {
			out = append(out, c2)
		}
	}
	slices.SortFunc(out, func(a, b C2Container) int {
		return cmp.Compare(a.ID, b.ID)
	})
	return out
}
