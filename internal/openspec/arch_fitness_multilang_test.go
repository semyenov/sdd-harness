package openspec

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeMultilangFixture(t *testing.T, root, relPath, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func TestCheckArchitectureMultilang_JVM_JavaAndKotlin(t *testing.T) {
	root := t.TempDir()
	writeMultilangFixture(t, root, "openspec/architecture.yaml", `schema_version: v1
repo_id: acme-jvm
kind: service
stack: jvm
components:
  - id: api
    packages: ["src/main/java/com/acme/api/..."]
    allowed_imports: ["domain"]
  - id: domain
    packages: ["src/main/java/com/acme/domain/..."]
  - id: storage
    packages: ["src/main/java/com/acme/storage/..."]
`)
	writeMultilangFixture(t, root, "src/main/java/com/acme/domain/Order.java", `package com.acme.domain;
public class Order {}
`)
	writeMultilangFixture(t, root, "src/main/java/com/acme/storage/OrderRepo.java", `package com.acme.storage;
public class OrderRepo {}
`)
	writeMultilangFixture(t, root, "src/main/java/com/acme/api/OrderController.java", `package com.acme.api;
import com.acme.domain.Order;
import com.acme.storage.OrderRepo;
import java.util.List;
public class OrderController {}
`)
	writeMultilangFixture(t, root, "src/main/java/com/acme/api/KotlinHandler.kt", `package com.acme.api
import com.acme.storage.OrderRepo
class KotlinHandler
`)

	rep, err := CheckArchitecture(context.Background(), root)
	if err != nil {
		t.Fatalf("CheckArchitecture: %v", err)
	}
	if rep.C3Status != C3StatusFailed {
		t.Fatalf("expected failed, got %q (violations=%+v)", rep.C3Status, rep.Violations)
	}
	if rep.CheckedPackages != 3 {
		t.Fatalf("expected 3 checked packages, got %d", rep.CheckedPackages)
	}
	if len(rep.Violations) != 1 {
		t.Fatalf("expected 1 deduplicated forbidden_import violation, got %+v", rep.Violations)
	}
	v := rep.Violations[0]
	if v.Rule != "forbidden_import" || v.Component != "api" || v.Package != "src/main/java/com/acme/api" || v.ForbiddenImport != "src/main/java/com/acme/storage" {
		t.Fatalf("unexpected violation: %+v", v)
	}
}

func TestCheckArchitectureMultilang_TS_RelativeAndImportOnlyFile(t *testing.T) {
	root := t.TempDir()
	writeMultilangFixture(t, root, "openspec/architecture.yaml", `schema_version: v1
repo_id: acme-ts
kind: web
stack: ts
components:
  - id: ui
    packages: ["src/ui/..."]
    allowed_imports: ["shared"]
  - id: shared
    packages: ["src/shared/..."]
  - id: server
    packages: ["src/server/..."]
`)
	writeMultilangFixture(t, root, "src/shared/types.ts", `export interface User { id: string; }
`)
	writeMultilangFixture(t, root, "src/server/db.ts", `export function query() { return 1; }
`)
	// Symbol-less entrypoint file (len(syms) == 0) that imports from forbidden server component and external react.
	writeMultilangFixture(t, root, "src/ui/bootstrap.ts", `import React from "react";
import { User } from "../shared/types";
import { query } from "../server/db";
query();
`)

	rep, err := CheckArchitecture(context.Background(), root)
	if err != nil {
		t.Fatalf("CheckArchitecture: %v", err)
	}
	if rep.C3Status != C3StatusFailed {
		t.Fatalf("expected failed, got %q", rep.C3Status)
	}
	if len(rep.Violations) != 1 {
		t.Fatalf("expected 1 violation, got %+v", rep.Violations)
	}
	v := rep.Violations[0]
	if v.Rule != "forbidden_import" || v.Package != "src/ui" || v.ForbiddenImport != "src/server" {
		t.Fatalf("unexpected violation: %+v", v)
	}
}

func TestCheckArchitectureMultilang_Python_AbsoluteAndRelative(t *testing.T) {
	root := t.TempDir()
	writeMultilangFixture(t, root, "openspec/architecture.yaml", `schema_version: v1
repo_id: acme-py
kind: service
stack: python
components:
  - id: web
    packages: ["app/web/..."]
    allowed_imports: ["core"]
  - id: core
    packages: ["app/core/..."]
  - id: db
    packages: ["app/db/..."]
`)
	writeMultilangFixture(t, root, "app/core/service.py", `def run():
    return True
`)
	writeMultilangFixture(t, root, "app/db/repo.py", `def fetch():
    return []
`)
	writeMultilangFixture(t, root, "app/web/views.py", `import os
from app.core import service
from ..db import repo

def handle():
    return repo.fetch()
`)

	rep, err := CheckArchitecture(context.Background(), root)
	if err != nil {
		t.Fatalf("CheckArchitecture: %v", err)
	}
	if rep.C3Status != C3StatusFailed {
		t.Fatalf("expected failed, got %q", rep.C3Status)
	}
	if len(rep.Violations) != 1 {
		t.Fatalf("expected 1 violation, got %+v", rep.Violations)
	}
	v := rep.Violations[0]
	if v.Rule != "forbidden_import" || v.Package != "app/web" || v.ForbiddenImport != "app/db" {
		t.Fatalf("unexpected violation: %+v", v)
	}
}

func TestCheckArchitectureMultilang_Rust_CrateAndSuper(t *testing.T) {
	root := t.TempDir()
	writeMultilangFixture(t, root, "openspec/architecture.yaml", `schema_version: v1
repo_id: acme-rs
kind: service
stack: rust
components:
  - id: api
    packages: ["src/api/..."]
    allowed_imports: ["domain"]
  - id: domain
    packages: ["src/domain/..."]
  - id: store
    packages: ["src/store/..."]
`)
	writeMultilangFixture(t, root, "src/domain/mod.rs", `pub struct Entity;
`)
	writeMultilangFixture(t, root, "src/store/mod.rs", `pub struct Repo;
`)
	writeMultilangFixture(t, root, "src/api/handler.rs", `use serde::Serialize;
use crate::domain::Entity;
use crate::store::{Repo};
pub fn handle() {}
`)

	rep, err := CheckArchitecture(context.Background(), root)
	if err != nil {
		t.Fatalf("CheckArchitecture: %v", err)
	}
	if rep.C3Status != C3StatusFailed {
		t.Fatalf("expected failed, got %q (violations=%+v)", rep.C3Status, rep.Violations)
	}
	if len(rep.Violations) != 1 {
		t.Fatalf("expected 1 violation, got %+v", rep.Violations)
	}
	v := rep.Violations[0]
	if v.Rule != "forbidden_import" || v.Package != "src/api" || v.ForbiddenImport != "src/store" {
		t.Fatalf("unexpected violation: %+v", v)
	}
}

func TestCheckArchitectureMultilang_AllowedImportsPass(t *testing.T) {
	root := t.TempDir()
	writeMultilangFixture(t, root, "openspec/architecture.yaml", `schema_version: v1
repo_id: acme-clean
kind: web
stack: ts
components:
  - id: ui
    packages: ["src/ui/..."]
    allowed_imports: ["shared"]
  - id: shared
    packages: ["src/shared/..."]
`)
	writeMultilangFixture(t, root, "src/shared/util.ts", `export function helper() { return 42; }
`)
	writeMultilangFixture(t, root, "src/ui/app.ts", `import { helper } from "../shared/util";
export function main() { return helper(); }
`)

	rep, err := CheckArchitecture(context.Background(), root)
	if err != nil {
		t.Fatalf("CheckArchitecture: %v", err)
	}
	if rep.C3Status != C3StatusPassed {
		t.Fatalf("expected passed, got %q (violations=%+v)", rep.C3Status, rep.Violations)
	}
	if rep.CheckedPackages != 2 {
		t.Fatalf("expected 2 checked packages, got %d", rep.CheckedPackages)
	}
}

func TestCheckArchitectureMultilang_OrphanAndOverlapAndLegibility(t *testing.T) {
	// 1. Default orphan_mode=error + overlapping_component
	root := t.TempDir()
	writeMultilangFixture(t, root, "openspec/architecture.yaml", `schema_version: v1
repo_id: acme-policy
kind: service
stack: python
fitness:
  max_file_lines: 5
components:
  - id: a
    packages: ["app/shared/..."]
  - id: b
    packages: ["app/shared/..."]
`)
	writeMultilangFixture(t, root, "app/shared/big.py", strings.Repeat("x = 1\n", 8))
	writeMultilangFixture(t, root, "app/orphan/mod.py", "y = 2\n")

	rep, err := CheckArchitecture(context.Background(), root)
	if err != nil {
		t.Fatalf("CheckArchitecture: %v", err)
	}
	if rep.C3Status != C3StatusFailed {
		t.Fatalf("expected failed, got %q", rep.C3Status)
	}
	var sawOrphan, sawOverlap bool
	for _, v := range rep.Violations {
		if v.Rule == "uncovered_package" && v.Package == "app/orphan" {
			sawOrphan = true
		}
		if v.Rule == "overlapping_component" && v.Package == "app/shared" {
			sawOverlap = true
		}
	}
	if !sawOrphan || !sawOverlap {
		t.Fatalf("expected uncovered_package and overlapping_component, got %+v", rep.Violations)
	}
	if rep.Legibility == nil || len(rep.Legibility.OversizedFiles) != 1 || rep.Legibility.OversizedFiles[0].Path != "app/shared/big.py" {
		t.Fatalf("expected oversized file app/shared/big.py, got %+v", rep.Legibility)
	}

	// 2. orphan_mode=warning should pass C3Status and emit warnings
	writeMultilangFixture(t, root, "openspec/architecture.yaml", `schema_version: v1
repo_id: acme-policy
kind: service
stack: python
fitness:
  orphan_mode: warning
  max_file_lines: 5
components:
  - id: a
    packages: ["app/shared/..."]
`)
	repWarn, err := CheckArchitecture(context.Background(), root)
	if err != nil {
		t.Fatalf("CheckArchitecture warning mode: %v", err)
	}
	if repWarn.C3Status != C3StatusPassed {
		t.Fatalf("expected passed in warning mode, got %q (violations=%+v)", repWarn.C3Status, repWarn.Violations)
	}
	var sawOrphanWarn, sawBudgetWarn bool
	for _, w := range repWarn.Warnings {
		if w.Rule == "uncovered_package" && w.Package == "app/orphan" {
			sawOrphanWarn = true
		}
		if w.Rule == "file_line_budget" && w.Path == "app/shared/big.py" {
			sawBudgetWarn = true
		}
	}
	if !sawOrphanWarn || !sawBudgetWarn {
		t.Fatalf("expected uncovered_package and file_line_budget warnings, got %+v", repWarn.Warnings)
	}
}

func TestCheckArchitectureMultilang_NonCodeStacksSkipped(t *testing.T) {
	for _, stack := range []string{"docs", "infra"} {
		root := t.TempDir()
		writeMultilangFixture(t, root, "openspec/architecture.yaml", "schema_version: v1\nrepo_id: acme-"+stack+"\nkind: "+stack+"\nstack: "+stack+"\n")
		rep, err := CheckArchitecture(context.Background(), root)
		if err != nil {
			t.Fatalf("CheckArchitecture(%s): %v", stack, err)
		}
		if rep.C3Status != C3StatusSkippedNonGo {
			t.Fatalf("stack %s: expected skipped_non_go, got %q", stack, rep.C3Status)
		}
	}
}
