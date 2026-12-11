package openspec

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"slices"
	"strconv"
	"strings"
)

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
