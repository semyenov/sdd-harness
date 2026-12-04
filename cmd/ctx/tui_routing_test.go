package main

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/tui/workbench"
)

func TestTuiRoutingDefaultVsExplicitOpenTUIHasNoSilentFallback(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	repo := t.TempDir()

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()

	// По умолчанию ctx tui не требует Bun, возвращает ErrNoTTY на неинтерактивных каналах
	// и выводит краткую русскоязычную подсказку с англоязычными подкомандами.
	var out, errOut bytes.Buffer
	t.Setenv("PATH", "")
	err = runCLI([]string{"tui", "--repo", repo}, r, w, &errOut)
	if !errors.Is(err, workbench.ErrNoTTY) {
		t.Fatalf("expected ErrNoTTY for default ctx tui without Bun, got %v", err)
	}
	for _, want := range []string{"Быстрый старт:", "ctx next", "status, sync, search, spec, proposal, worktree, chat, tui"} {
		if !strings.Contains(errOut.String(), want) {
			t.Fatalf("expected %q in non-TTY ctx tui guidance:\n%s", want, errOut.String())
		}
	}

	// Явный вызов ctx tui --opentui направляется в лаунчер OpenTUI и возвращает ErrNoTTY
	// с русскоязычной подсказкой без скрытого отката к Go TUI.
	out.Reset()
	errOut.Reset()
	err = runCLI([]string{"tui", "--opentui", "--repo", repo}, r, w, &errOut)
	if !errors.Is(err, workbench.ErrNoTTY) {
		t.Fatalf("expected ErrNoTTY for explicit ctx tui --opentui, got %v", err)
	}
	for _, want := range []string{"Быстрый старт:", "ctx next", "status, sync, search, spec, proposal, worktree, chat, tui"} {
		if !strings.Contains(errOut.String(), want) {
			t.Fatalf("expected %q in non-TTY ctx tui --opentui guidance:\n%s", want, errOut.String())
		}
	}

	// Headless-режим ctx tui --headless по умолчанию успешно запускается без Bun в PATH.
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"tui", "--headless", "--repo", repo}, r, &out, &errOut); err != nil {
		t.Fatalf("expected headless default Go TUI to run without Bun, got %v", err)
	}

	// Явный поиск каталога OpenTUI завершается понятной ошибкой при отсутствии (без скрытого выбора Go).
	if _, err := openTUIDirectory(t.TempDir()); err == nil || !strings.Contains(err.Error(), "клиент OpenTUI не найден") {
		t.Fatalf("expected explicit OpenTUI not-found error, got %v", err)
	}
}
