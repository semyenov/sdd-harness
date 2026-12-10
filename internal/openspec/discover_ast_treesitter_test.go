package openspec

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestSupportedTreeSitterGrammars_StrictMITProfile(t *testing.T) {
	grammars := SupportedTreeSitterGrammars()
	if len(grammars) == 0 {
		t.Fatal("expected non-empty Tree-sitter grammar registry")
	}
	allowed := map[string]bool{
		"MIT":          true,
		"Apache-2.0":   true,
		"BSD-2-Clause": true,
		"BSD-3-Clause": true,
	}
	for _, g := range grammars {
		if !allowed[g.License] {
			t.Fatalf("grammar %q has non-permissive license %q", g.Grammar, g.License)
		}
		if len(g.Extensions) == 0 {
			t.Fatalf("grammar %q has no extensions", g.Grammar)
		}
	}
}

func TestDiscoverRepository_PolyglotTreeSitterSymbolGraph(t *testing.T) {
	dir := t.TempDir()

	// Go
	writeDiscoverTestFile(t, dir, "go.mod", "module example.com/polyglot\n\ngo 1.26\n")
	writeDiscoverTestFile(t, dir, "internal/core/core.go", `package core

import "fmt"

type Engine interface {
	Run() error
}

func NewEngine() string { return fmt.Sprint("ok") }
`)

	// Java
	writeDiscoverTestFile(t, dir, "services/orders/OrderService.java", `package com.example.orders;

import java.util.List;
import com.example.common.Money;

public interface OrderRepo {
    List<String> findAll();
}

public class OrderService {
    private void helper() {}
}

class PackagePrivateHelper {}
`)

	// TypeScript
	writeDiscoverTestFile(t, dir, "web/api/client.ts", `import { HttpClient } from "./http";

export interface ApiResponse {
  ok: boolean;
}

export type RequestId = string;

export class ApiClient {}

export function createClient(): ApiClient {
  return new ApiClient();
}

function internalHelper() {}
`)

	// JavaScript
	writeDiscoverTestFile(t, dir, "web/utils/format.js", `import dayjs from "dayjs";

export class Formatter {}

export const formatDate = (d) => dayjs(d);

const privateFn = () => 1;
`)

	// Python
	writeDiscoverTestFile(t, dir, "ml/pipeline/runner.py", `import os
from pathlib import Path

class PipelineRunner:
    pass

class _InternalCache:
    pass

def run_pipeline():
    return Path(os.getcwd())

def _private_step():
    pass
`)

	// Kotlin
	writeDiscoverTestFile(t, dir, "android/auth/AuthManager.kt", `package com.example.auth

import kotlinx.coroutines.flow.Flow

interface TokenStore {
    fun get(): String
}

class AuthManager

private class SecretBox

fun createAuth(): AuthManager = AuthManager()

private fun hiddenHelper() {}
`)

	// Rust
	writeDiscoverTestFile(t, dir, "crates/engine/lib.rs", `use std::collections::HashMap;

pub trait Executor {
    fn execute(&self);
}

pub struct Runtime {
    pub id: u64,
}

pub enum State {
    Ready,
}

pub fn start_runtime() {}

struct PrivateState;
fn internal_fn() {}
`)

	rep, err := DiscoverRepository(context.Background(), dir)
	if err != nil {
		t.Fatalf("DiscoverRepository: %v", err)
	}

	byKey := make(map[string]PackageSymbolIndex, len(rep.SymbolGraph))
	for _, pkg := range rep.SymbolGraph {
		byKey[pkg.Dir+":"+pkg.Language] = pkg
	}

	assertHasSymbols := func(key, wantPkg string, wantSyms []SymbolEntry, wantImport string) {
		t.Helper()
		pkg, ok := byKey[key]
		if !ok {
			t.Fatalf("missing SymbolGraph entry for %s; got keys: %+v", key, rep.SymbolGraph)
		}
		if wantPkg != "" && pkg.Package != wantPkg {
			t.Fatalf("%s: expected package %q, got %q", key, wantPkg, pkg.Package)
		}
		for _, ws := range wantSyms {
			if !slices.Contains(pkg.Symbols, ws) {
				t.Fatalf("%s: expected symbol %+v in %+v", key, ws, pkg.Symbols)
			}
		}
		if wantImport != "" && !slices.Contains(pkg.Imports, wantImport) {
			t.Fatalf("%s: expected import %q in %+v", key, wantImport, pkg.Imports)
		}
	}

	assertHasSymbols("internal/core:go", "core", []SymbolEntry{
		{Name: "Engine", Kind: "interface"},
		{Name: "NewEngine", Kind: "func"},
	}, "fmt")

	assertHasSymbols("services/orders:java", "com.example.orders", []SymbolEntry{
		{Name: "OrderRepo", Kind: "interface"},
		{Name: "OrderService", Kind: "class"},
	}, "java.util.List")

	assertHasSymbols("web/api:typescript", "api", []SymbolEntry{
		{Name: "ApiResponse", Kind: "interface"},
		{Name: "ApiClient", Kind: "class"},
		{Name: "RequestId", Kind: "type"},
		{Name: "createClient", Kind: "func"},
	}, "./http")

	assertHasSymbols("web/utils:javascript", "utils", []SymbolEntry{
		{Name: "Formatter", Kind: "class"},
		{Name: "formatDate", Kind: "func"},
	}, "dayjs")

	assertHasSymbols("ml/pipeline:python", "pipeline", []SymbolEntry{
		{Name: "PipelineRunner", Kind: "class"},
		{Name: "run_pipeline", Kind: "func"},
	}, "os")

	assertHasSymbols("android/auth:kotlin", "com.example.auth", []SymbolEntry{
		{Name: "TokenStore", Kind: "interface"},
		{Name: "AuthManager", Kind: "class"},
		{Name: "createAuth", Kind: "func"},
	}, "kotlinx.coroutines.flow.Flow")

	assertHasSymbols("crates/engine:rust", "engine", []SymbolEntry{
		{Name: "Executor", Kind: "trait"},
		{Name: "Runtime", Kind: "struct"},
		{Name: "State", Kind: "enum"},
		{Name: "start_runtime", Kind: "func"},
	}, "std::collections::HashMap")

	md := FormatDiscoverMarkdown(rep)
	if !strings.Contains(md, "## AST Symbol Graph") {
		t.Fatalf("expected multi-language heading in markdown:\n%s", md)
	}
}

func TestDiscoverRepository_TreeSitterPrivateAndTestExcluded(t *testing.T) {
	dir := t.TempDir()

	writeDiscoverTestFile(t, dir, "src/OrderTest.java", "public class OrderTest {}")
	writeDiscoverTestFile(t, dir, "src/client.test.ts", "export function testClient() {}")
	writeDiscoverTestFile(t, dir, "src/test_runner.py", "def test_something():\n    pass\n")
	writeDiscoverTestFile(t, dir, "src/engine_test.rs", "pub fn test_engine() {}")

	// Only private declarations in non-test files.
	writeDiscoverTestFile(t, dir, "src/hidden.py", "def _secret():\n    pass\n")
	writeDiscoverTestFile(t, dir, "src/hidden.ts", "function notExported() {}\n")
	writeDiscoverTestFile(t, dir, "src/hidden.rs", "fn private_fn() {}\n")

	rep, err := DiscoverRepository(context.Background(), dir)
	if err != nil {
		t.Fatalf("DiscoverRepository: %v", err)
	}
	if len(rep.SymbolGraph) != 0 {
		t.Fatalf("expected empty SymbolGraph for test/private-only repo, got %+v", rep.SymbolGraph)
	}
}

func TestDiscoverRepository_TreeSitterOversizedMalformedAndCtxIgnore(t *testing.T) {
	dir := t.TempDir()

	writeDiscoverTestFile(t, dir, ".ctxignore", "generated/\n")
	writeDiscoverTestFile(t, dir, "generated/gen.ts", "export class GeneratedModel {}\n")

	// Oversized file (> 512 KiB) must be skipped safely.
	oversized := "export class TooBig {}\n" + strings.Repeat("// padding\n", 60000)
	writeDiscoverTestFile(t, dir, "src/huge/bundle.js", oversized)

	// Malformed syntax must not fail discovery.
	writeDiscoverTestFile(t, dir, "src/broken/bad.java", "public class {{{{{ broken")

	// Valid sibling file must still be indexed.
	writeDiscoverTestFile(t, dir, "src/ok/service.py", "class HealthyService:\n    pass\n")

	rep, err := DiscoverRepository(context.Background(), dir)
	if err != nil {
		t.Fatalf("DiscoverRepository: %v", err)
	}
	if len(rep.SymbolGraph) != 1 {
		t.Fatalf("expected exactly 1 valid package in SymbolGraph, got %+v", rep.SymbolGraph)
	}
	if rep.SymbolGraph[0].Dir != "src/ok" || rep.SymbolGraph[0].Language != "python" {
		t.Fatalf("unexpected SymbolGraph entry: %+v", rep.SymbolGraph[0])
	}
}
