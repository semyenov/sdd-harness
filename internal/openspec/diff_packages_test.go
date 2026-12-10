package openspec

import (
	"slices"
	"testing"
)

func TestResolveChangedGoPackages(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		files []string
		want  []string
	}{
		{
			name:  "empty input returns empty slice",
			files: nil,
			want:  []string{},
		},
		{
			name: "multiple Go files across packages resolve to sorted unique list",
			files: []string{
				"internal/api/server.go",
				"cmd/ctx/main.go",
				"internal/api/routes.go",
			},
			want: []string{"./cmd/ctx", "./internal/api"},
		},
		{
			name: "leading dot-slash and duplicate paths are normalized",
			files: []string{
				"./internal/openspec/diff_packages.go",
				"internal/openspec/diff_packages_test.go",
				" internal/openspec//diff_packages.go ",
			},
			want: []string{"./internal/openspec"},
		},
		{
			name: "root Go file resolves to dot package",
			files: []string{
				"tools.go",
			},
			want: []string{"."},
		},
		{
			name: "go.mod triggers full run",
			files: []string{
				"internal/api/server.go",
				"go.mod",
			},
			want: []string{"./..."},
		},
		{
			name: "go.sum triggers full run",
			files: []string{
				"go.sum",
			},
			want: []string{"./..."},
		},
		{
			name: "internal/contracts triggers full run",
			files: []string{
				"docs/guide.md",
				"internal/contracts/types.go",
			},
			want: []string{"./..."},
		},
		{
			name: "nested internal/contracts file triggers full run",
			files: []string{
				"internal/contracts/v1/schema.json",
			},
			want: []string{"./..."},
		},
		{
			name: "documentation-only edits return empty slice",
			files: []string{
				"docs/architecture.md",
				"README.md",
				"openspec/changes/diff-fast-verification/proposal.md",
			},
			want: []string{},
		},
		{
			name: "go files inside docs or openspec are ignored",
			files: []string{
				"docs/examples/sample.go",
				"openspec/examples/sample.go",
			},
			want: []string{},
		},
		{
			name: "mixed docs and Go files return only Go packages",
			files: []string{
				"README.md",
				"docs/guide.md",
				"openspec/changes/diff-fast-verification/tasks.md",
				"internal/store/repo.go",
			},
			want: []string{"./internal/store"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := ResolveChangedGoPackages(tc.files)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("ResolveChangedGoPackages(%v) = %v, want %v", tc.files, got, tc.want)
			}
		})
	}
}
