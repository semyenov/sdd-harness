package openspec

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/token"
	"slices"
	"strconv"
	"strings"
)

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
		g.addDIWiringAndImpl(ifaceNodeID, dstC3ID, dstComp.ID, ifaceMethod, call, w)
	}
}

func (g *traceGraphBuilder) addDIWiringAndImpl(ifaceNodeID, dstC3ID, dstCompID string, ifaceMethod *goInterfaceMethod, call *injectedInterfaceCall, w goDIWiring) {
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

	impl := g.idx.findMethodInPkg(w.concretePkg, w.concreteType, ifaceMethod.method)
	if impl == nil {
		return
	}
	implSym := impl.displaySymbol()
	implNodeID := fmt.Sprintf("c4:impl:%s:%s", impl.file, implSym)
	g.addNode(C4TraceNode{
		ID:          implNodeID,
		Level:       "C4",
		Kind:        "concrete_method",
		Label:       implSym,
		RepoID:      g.manifest.RepoID,
		ComponentID: dstCompID,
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
