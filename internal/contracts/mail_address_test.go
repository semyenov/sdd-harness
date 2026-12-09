package contracts

import "testing"

func TestParseMailAddress(t *testing.T) {
	tests := []struct {
		name       string
		raw        string
		wantRaw    string
		wantKind   string
		wantLocal  string
		wantTarget string
		wantErr    bool
	}{
		{
			name:       "human address",
			raw:        "admin@human",
			wantRaw:    "admin@human",
			wantKind:   MailRecipientHuman,
			wantLocal:  "admin",
			wantTarget: "human",
		},
		{
			name:       "agent worktree address",
			raw:        "AGY@sdd-harness/feat-agent-mail-addressing",
			wantRaw:    "agy@sdd-harness/feat-agent-mail-addressing",
			wantKind:   MailRecipientAgent,
			wantLocal:  "agy",
			wantTarget: "sdd-harness/feat-agent-mail-addressing",
		},
		{
			name:       "agent fallback actor address",
			raw:        "codex@admin",
			wantRaw:    "codex@admin",
			wantKind:   MailRecipientAgent,
			wantLocal:  "codex",
			wantTarget: "admin",
		},
		{
			name:       "team broadcast",
			raw:        "TEAM@ALL",
			wantRaw:    MailAddressTeamAll,
			wantKind:   MailRecipientTeam,
			wantLocal:  "team",
			wantTarget: "all",
		},
		{
			name:       "system address",
			raw:        "system@ctx",
			wantRaw:    MailAddressSystem,
			wantKind:   MailRecipientSystem,
			wantLocal:  "system",
			wantTarget: "ctx",
		},
		{
			name:    "empty",
			raw:     "",
			wantErr: true,
		},
		{
			name:    "whitespace",
			raw:     "admin @human",
			wantErr: true,
		},
		{
			name:    "path traversal",
			raw:     "agy@sdd-harness/../secret",
			wantErr: true,
		},
		{
			name:    "absolute host path",
			raw:     "agy@/Users/alice/repo",
			wantErr: true,
		},
		{
			name:    "double at",
			raw:     "a@b@human",
			wantErr: true,
		},
		{
			name:    "human with slash",
			raw:     "a/b@human",
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseMailAddress(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseMailAddress(%q) = %+v, want error", tc.raw, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseMailAddress(%q) unexpected error: %v", tc.raw, err)
			}
			if got.Raw != tc.wantRaw || got.Kind != tc.wantKind || got.Local != tc.wantLocal || got.Target != tc.wantTarget {
				t.Fatalf("ParseMailAddress(%q) = %+v, want raw=%q kind=%q local=%q target=%q",
					tc.raw, got, tc.wantRaw, tc.wantKind, tc.wantLocal, tc.wantTarget)
			}
		})
	}
}

func TestDeriveTaskMessageAddresses(t *testing.T) {
	from, to, kind := DeriveTaskMessageAddresses("agent", "admin", "codex", "", "", "alice", "", "")
	if from != "codex@admin" || to != "alice@human" || kind != MailRecipientHuman {
		t.Fatalf("got (%q, %q, %q), want (codex@admin, alice@human, human)", from, to, kind)
	}

	from, to, kind = DeriveTaskMessageAddresses("human", "admin", "", "", "", "admin", "agy", "sdd-harness/feat-mail")
	if from != "admin@human" || to != "agy@sdd-harness/feat-mail" || kind != MailRecipientAgent {
		t.Fatalf("got (%q, %q, %q), want (admin@human, agy@sdd-harness/feat-mail, agent)", from, to, kind)
	}

	from, to, kind = DeriveTaskMessageAddresses("human", "admin", "", "", "", "", "", "")
	if from != "admin@human" || to != MailAddressTeamAll || kind != MailRecipientTeam {
		t.Fatalf("got (%q, %q, %q), want (admin@human, team@all, team)", from, to, kind)
	}
}

func TestEqualMailAddress(t *testing.T) {
	if !EqualMailAddress("admin@human", "ADMIN@human") {
		t.Fatal("expected equal human addresses")
	}
	if EqualMailAddress("admin@human", "agy@sdd-harness/feat-mail") {
		t.Fatal("expected different addresses for human and agent")
	}
	if EqualMailAddress("bad", "bad") {
		t.Fatal("expected invalid addresses not to be equal")
	}
}
