package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/alecthomas/kong"
)

func TestNotifyTestCLI(t *testing.T) {
	orig := sendTestNotificationFn
	t.Cleanup(func() { sendTestNotificationFn = orig })

	called := false
	sendTestNotificationFn = func(_ context.Context) error {
		called = true
		return nil
	}

	var out bytes.Buffer
	var cli CLI
	cli.out = &out
	cli.errOut = &out
	parser, err := kong.New(&cli, kong.Name("ctx"), kong.Writers(&out, &out), kong.Exit(func(int) {}))
	if err != nil {
		t.Fatalf("kong.New: %v", err)
	}
	kctx, err := parser.Parse([]string{"notify", "test"})
	if err != nil {
		t.Fatalf("parse notify test: %v", err)
	}
	if err := kctx.Run(&cli); err != nil {
		t.Fatalf("run notify test: %v", err)
	}
	if !called {
		t.Fatalf("expected sendTestNotificationFn to be called")
	}
	if !strings.Contains(out.String(), "Тестовое системное уведомление отправлено.") {
		t.Fatalf("unexpected output: %s", out.String())
	}

	// При SDD_DESKTOP_NOTIFY=0 команда должна вывести предупреждение о выключенных уведомлениях в демоне.
	t.Setenv("SDD_DESKTOP_NOTIFY", "0")
	out.Reset()
	kctx2, err := parser.Parse([]string{"notify", "test"})
	if err != nil {
		t.Fatalf("parse notify test (disabled env): %v", err)
	}
	if err := kctx2.Run(&cli); err != nil {
		t.Fatalf("run notify test (disabled env): %v", err)
	}
	if !strings.Contains(out.String(), "SDD_DESKTOP_NOTIFY") {
		t.Fatalf("expected disabled env warning in output, got: %s", out.String())
	}
}
