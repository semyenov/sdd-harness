package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type ContextTreeNode struct {
	URI           string                `json:"uri"`
	Name          string                `json:"name"`
	IsDir         bool                  `json:"is_dir"`
	Abstract      string                `json:"abstract,omitempty"`
	MaterialID    string                `json:"material_id,omitempty"`
	Zone          contracts.ContextZone `json:"zone,omitempty"`
	SourceVersion string                `json:"source_version,omitempty"`
	BlobSHA256    string                `json:"blob_sha256,omitempty"`
	Children      []ContextTreeNode     `json:"children,omitempty"`
}

type ContextTreeInput struct {
	URI   string `query:"uri" default:"viking://resources"`
	Depth int    `query:"depth" default:"3"`
}

type ContextTreeOutput struct {
	Body struct {
		RootURI  string            `json:"root_uri"`
		Source   string            `json:"source"` // "openviking" | "postgres_fallback"
		Degraded bool              `json:"degraded"`
		Warning  string            `json:"warning,omitempty"`
		Nodes    []ContextTreeNode `json:"nodes"`
	}
}

type ContextNodeInput struct {
	URI   string `query:"uri"`
	Layer string `query:"layer" default:"l2"`
}

type ContextNodeMaterial struct {
	ID            string                `json:"id"`
	Title         string                `json:"title"`
	Zone          contracts.ContextZone `json:"zone"`
	Revision      int64                 `json:"revision"`
	SourceVersion string                `json:"source_version,omitempty"`
	BlobSHA256    string                `json:"blob_sha256"`
	TOC           []contracts.TOCEntry  `json:"toc,omitempty"`
	Provenance    map[string]any        `json:"provenance,omitempty"`
}

type ContextNodeOutput struct {
	Body struct {
		URI      string               `json:"uri"`
		IsDir    bool                 `json:"is_dir"`
		Layer    string               `json:"layer"`
		Source   string               `json:"source"`
		Degraded bool                 `json:"degraded"`
		Warning  string               `json:"warning,omitempty"`
		Content  string               `json:"content"`
		Material *ContextNodeMaterial `json:"material,omitempty"`
	}
}

type ContextSkillItem struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Content     string `json:"content"`
}

type ContextSkillsOutput struct {
	Body struct {
		Source   string             `json:"source"`
		Degraded bool               `json:"degraded"`
		Warning  string             `json:"warning,omitempty"`
		Skills   []ContextSkillItem `json:"skills"`
	}
}

func registerContextExplorerRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "get-context-tree",
		Method:      http.MethodGet,
		Path:        "/api/v1/context/tree",
		Summary:     "Browse hierarchical viking:// context tree (OpenViking with PostgreSQL fallback)",
	}, func(ctx context.Context, in *ContextTreeInput) (*ContextTreeOutput, error) {
		rawURI := strings.TrimSpace(in.URI)
		if rawURI == "" {
			rawURI = "viking://resources"
		}
		cleanURI, err := openviking.ValidateReadURI(rawURI)
		if err != nil {
			return nil, huma.Error403Forbidden(err.Error())
		}
		depth := in.Depth
		if depth <= 0 {
			depth = 3
		}
		if depth > 6 {
			depth = 6
		}

		activeMats, err := deps.Repo.ListActiveMaterials(ctx, []contracts.ContextZone{contracts.ZoneConfirmed, contracts.ZoneTeam})
		if err != nil {
			return nil, huma.Error500InternalServerError("load active materials failed", err)
		}
		byURI := indexMaterialsByURI(activeMats)
		dedupMats := materialsFromIndex(byURI)

		out := &ContextTreeOutput{}
		out.Body.RootURI = cleanURI

		if browser, ok := deps.OV.(openviking.Browser); ok && deps.OV != nil {
			ovCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
			ovNodes, ovErr := browser.Tree(ovCtx, cleanURI, depth)
			cancel()
			if ovErr == nil {
				out.Body.Source = "openviking"
				out.Body.Degraded = false
				out.Body.Nodes = enrichOVNodes(ovNodes, byURI)
				return out, nil
			}
			out.Body.Warning = "OpenViking временно недоступен, отображается проекция PostgreSQL"
		} else {
			out.Body.Warning = "OpenViking не настроен, отображается проекция PostgreSQL"
		}

		out.Body.Source = "postgres_fallback"
		out.Body.Degraded = true
		if cleanURI == "viking://agent/skills" || strings.HasPrefix(cleanURI, "viking://agent/skills/") {
			out.Body.Nodes = buildBuiltinSkillsTree(cleanURI)
		} else {
			out.Body.Nodes = buildFallbackResourceTree(cleanURI, dedupMats, depth)
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-context-node",
		Method:      http.MethodGet,
		Path:        "/api/v1/context/node",
		Summary:     "Read L0 (abstract), L1 (overview), or L2 (full content) of a viking:// node",
	}, func(ctx context.Context, in *ContextNodeInput) (*ContextNodeOutput, error) {
		cleanURI, err := openviking.ValidateReadURI(in.URI)
		if err != nil {
			return nil, huma.Error403Forbidden(err.Error())
		}
		layer := strings.ToLower(strings.TrimSpace(in.Layer))
		if layer == "" {
			layer = "l2"
		}
		if layer != "l0" && layer != "l1" && layer != "l2" {
			return nil, huma.Error400BadRequest("layer must be one of l0, l1, l2")
		}

		activeMats, err := deps.Repo.ListActiveMaterials(ctx, []contracts.ContextZone{contracts.ZoneConfirmed, contracts.ZoneTeam})
		if err != nil {
			return nil, huma.Error500InternalServerError("load active materials failed", err)
		}
		byURI := indexMaterialsByURI(activeMats)
		dedupMats := materialsFromIndex(byURI)
		mat, hasMat := byURI[cleanURI]
		isDir := !hasMat && (cleanURI == "viking://resources" || cleanURI == "viking://agent/skills" || hasChildrenUnderURI(cleanURI, dedupMats))

		out := &ContextNodeOutput{}
		out.Body.URI = cleanURI
		out.Body.Layer = layer
		out.Body.IsDir = isDir
		if hasMat {
			out.Body.Material = &ContextNodeMaterial{
				ID:            mat.ID,
				Title:         mat.Title,
				Zone:          mat.Zone,
				Revision:      mat.Revision,
				SourceVersion: mat.SourceVersion,
				BlobSHA256:    mat.BlobSHA256,
				TOC:           mat.TOC,
				Provenance:    mat.Provenance,
			}
		}

		if browser, ok := deps.OV.(openviking.Browser); ok && deps.OV != nil {
			ovLayer := layer
			// В OpenViking /api/v1/content/read предназначен для файлов; для каталогов при l2 читаем L1 overview.
			if isDir && ovLayer == "l2" {
				ovLayer = "l1"
			}
			ovCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
			content, ovErr := browser.ReadLayer(ovCtx, cleanURI, ovLayer)
			cancel()
			if ovErr == nil {
				out.Body.Source = "openviking"
				out.Body.Degraded = false
				out.Body.Content = content
				return out, nil
			}
			out.Body.Warning = "OpenViking временно недоступен, отображается проекция PostgreSQL"
		} else {
			out.Body.Warning = "OpenViking не настроен, отображается проекция PostgreSQL"
		}

		out.Body.Source = "postgres_fallback"
		out.Body.Degraded = true

		if strings.HasPrefix(cleanURI, "viking://agent/skills") {
			skills := parseBuiltinSkillItems()
			if cleanURI == "viking://agent/skills" {
				out.Body.IsDir = true
				var sb strings.Builder
				if layer == "l0" {
					fmt.Fprintf(&sb, "Общие навыки агентов (%d навыков).", len(skills))
				} else {
					sb.WriteString("# Общие навыки агентов (`viking://agent/skills`)\n\n")
					for _, sk := range skills {
						fmt.Fprintf(&sb, "- **%s** (`%s`): %s\n", sk.Name, sk.URI, sk.Description)
					}
				}
				out.Body.Content = sb.String()
				return out, nil
			}
			for _, sk := range skills {
				if sk.URI == cleanURI || strings.TrimSuffix(sk.URI, "/SKILL.md") == cleanURI {
					out.Body.IsDir = false
					switch layer {
					case "l0":
						out.Body.Content = fmt.Sprintf("%s: %s", sk.Name, sk.Description)
					default:
						out.Body.Content = sk.Content
					}
					return out, nil
				}
			}
			return nil, huma.Error404NotFound("skill node not found")
		}

		if hasMat {
			out.Body.IsDir = false
			out.Body.Content = fallbackMaterialLayer(mat, layer)
			return out, nil
		}
		if cleanURI == "viking://resources" || isDir {
			out.Body.IsDir = true
			out.Body.Content = fallbackDirectoryLayer(cleanURI, dedupMats, layer)
			return out, nil
		}
		return nil, huma.Error404NotFound("context node not found")
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-context-skills",
		Method:      http.MethodGet,
		Path:        "/api/v1/context/skills",
		Summary:     "List read-only shared agent skills from viking://agent/skills/",
	}, func(ctx context.Context, _ *struct{}) (*ContextSkillsOutput, error) {
		out := &ContextSkillsOutput{}

		if browser, ok := deps.OV.(openviking.Browser); ok && deps.OV != nil {
			ovCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
			entries, ovErr := browser.List(ovCtx, "viking://agent/skills")
			if ovErr == nil {
				skills := make([]ContextSkillItem, 0, len(entries))
				partialFail := false
				for _, entry := range entries {
					if strings.HasPrefix(entry.Name, ".") {
						continue
					}
					skillURI := entry.URI
					if entry.IsDir && !strings.HasSuffix(skillURI, "/SKILL.md") {
						skillURI = strings.TrimRight(skillURI, "/") + "/SKILL.md"
					}
					content, readErr := browser.ReadLayer(ovCtx, skillURI, "l2")
					if readErr != nil {
						partialFail = true
						content = entry.Abstract
					}
					name, desc := parseSkillFrontmatter(content)
					if name == "" {
						name = entry.Name
					}
					if desc == "" {
						desc = entry.Abstract
					}
					skills = append(skills, ContextSkillItem{
						URI:         skillURI,
						Name:        name,
						Description: desc,
						Content:     content,
					})
				}
				cancel()
				sort.Slice(skills, func(i, j int) bool { return skills[i].Name < skills[j].Name })
				out.Body.Source = "openviking"
				out.Body.Degraded = partialFail
				if partialFail {
					out.Body.Warning = "Часть файлов навыков не удалось прочитать из OpenViking"
				}
				out.Body.Skills = skills
				return out, nil
			}
			cancel()
			out.Body.Warning = "OpenViking временно недоступен, показаны встроенные навыки"
		} else {
			out.Body.Warning = "OpenViking не настроен, показаны встроенные навыки"
		}

		out.Body.Source = "postgres_fallback"
		out.Body.Degraded = true
		out.Body.Skills = parseBuiltinSkillItems()
		return out, nil
	})
}

func indexMaterialsByURI(mats []store.MaterialRecord) map[string]store.MaterialRecord {
	byURI := make(map[string]store.MaterialRecord, len(mats))
	for _, m := range mats {
		u := strings.TrimRight(strings.TrimSpace(m.VikingURI), "/")
		if u == "" {
			continue
		}
		if prev, ok := byURI[u]; !ok || m.UpdatedAt.After(prev.UpdatedAt) {
			byURI[u] = m
		}
	}
	return byURI
}

func materialsFromIndex(byURI map[string]store.MaterialRecord) []store.MaterialRecord {
	out := make([]store.MaterialRecord, 0, len(byURI))
	for _, m := range byURI {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].VikingURI < out[j].VikingURI })
	return out
}

func enrichOVNodes(in []openviking.TreeNode, byURI map[string]store.MaterialRecord) []ContextTreeNode {
	out := make([]ContextTreeNode, 0, len(in))
	for _, n := range in {
		node := ContextTreeNode{
			URI:      n.URI,
			Name:     n.Name,
			IsDir:    n.IsDir,
			Abstract: n.Abstract,
		}
		if mat, ok := byURI[strings.TrimRight(n.URI, "/")]; ok {
			node.MaterialID = mat.ID
			node.Zone = mat.Zone
			node.SourceVersion = mat.SourceVersion
			node.BlobSHA256 = mat.BlobSHA256
			if node.Abstract == "" {
				node.Abstract = mat.Title
			}
		}
		if len(n.Children) > 0 {
			node.Children = enrichOVNodes(n.Children, byURI)
		}
		out = append(out, node)
	}
	return out
}

func hasChildrenUnderURI(dirURI string, mats []store.MaterialRecord) bool {
	prefix := strings.TrimRight(dirURI, "/") + "/"
	for _, m := range mats {
		if strings.HasPrefix(m.VikingURI, prefix) {
			return true
		}
	}
	return false
}

type fallbackDirBuilder struct {
	uri      string
	name     string
	subdirs  map[string]*fallbackDirBuilder
	files    []store.MaterialRecord
	allFiles []openviking.DirectoryEntry
}

func buildFallbackResourceTree(rootURI string, mats []store.MaterialRecord, maxDepth int) []ContextTreeNode {
	prefix := strings.TrimRight(rootURI, "/") + "/"
	root := &fallbackDirBuilder{
		uri:     strings.TrimRight(rootURI, "/"),
		subdirs: make(map[string]*fallbackDirBuilder),
	}

	for _, m := range mats {
		u := strings.TrimRight(strings.TrimSpace(m.VikingURI), "/")
		if !strings.HasPrefix(u, prefix) {
			continue
		}
		rel := strings.TrimPrefix(u, prefix)
		parts := strings.Split(rel, "/")
		if len(parts) == 0 {
			continue
		}
		cur := root
		for i := 0; i < len(parts)-1; i++ {
			seg := parts[i]
			next, ok := cur.subdirs[seg]
			if !ok {
				next = &fallbackDirBuilder{
					uri:     cur.uri + "/" + seg,
					name:    seg,
					subdirs: make(map[string]*fallbackDirBuilder),
				}
				cur.subdirs[seg] = next
			}
			cur = next
		}
		cur.files = append(cur.files, m)
		cur.allFiles = append(cur.allFiles, openviking.DirectoryEntry{
			URI:           m.VikingURI,
			Title:         m.Title,
			Zone:          string(m.Zone),
			SourceVersion: m.SourceVersion,
		})
	}

	return materializeFallbackDir(root, 1, maxDepth)
}

func materializeFallbackDir(dir *fallbackDirBuilder, depth, maxDepth int) []ContextTreeNode {
	var subNames []string
	for name := range dir.subdirs {
		subNames = append(subNames, name)
	}
	sort.Strings(subNames)

	out := make([]ContextTreeNode, 0, len(subNames)+len(dir.files))
	for _, name := range subNames {
		sub := dir.subdirs[name]
		var childSubNames []string
		for cn := range sub.subdirs {
			childSubNames = append(childSubNames, cn)
		}
		sort.Strings(childSubNames)
		relDir := strings.TrimPrefix(sub.uri, "viking://resources/")
		if sub.uri == "viking://resources" {
			relDir = ""
		}
		node := ContextTreeNode{
			URI:      sub.uri,
			Name:     sub.name,
			IsDir:    true,
			Abstract: openviking.BuildDirectoryAbstract(relDir, len(sub.files), childSubNames),
		}
		if depth < maxDepth {
			node.Children = materializeFallbackDir(sub, depth+1, maxDepth)
		}
		out = append(out, node)
	}

	files := make([]store.MaterialRecord, len(dir.files))
	copy(files, dir.files)
	sort.Slice(files, func(i, j int) bool { return files[i].VikingURI < files[j].VikingURI })
	for _, m := range files {
		out = append(out, ContextTreeNode{
			URI:           m.VikingURI,
			Name:          path.Base(strings.TrimPrefix(m.VikingURI, "viking://")),
			IsDir:         false,
			Abstract:      m.Title,
			MaterialID:    m.ID,
			Zone:          m.Zone,
			SourceVersion: m.SourceVersion,
			BlobSHA256:    m.BlobSHA256,
		})
	}
	return out
}

func fallbackMaterialLayer(m store.MaterialRecord, layer string) string {
	switch layer {
	case "l0":
		return fmt.Sprintf("%s (zone=%s, version=%s)", firstNonEmpty(m.Title, path.Base(m.VikingURI)), m.Zone, firstNonEmpty(m.SourceVersion, "n/a"))
	case "l1":
		var b strings.Builder
		fmt.Fprintf(&b, "# %s\n\n", firstNonEmpty(m.Title, path.Base(m.VikingURI)))
		fmt.Fprintf(&b, "- URI: `%s`\n- Zone: `%s`\n- Version: `%s`\n\n", m.VikingURI, m.Zone, firstNonEmpty(m.SourceVersion, "n/a"))
		if len(m.TOC) > 0 {
			b.WriteString("## Содержание\n\n")
			for _, entry := range m.TOC {
				fmt.Fprintf(&b, "- %s (строка %d)\n", entry.Title, entry.Line)
			}
		} else {
			snippet := strings.TrimSpace(m.BodyText)
			if len(snippet) > 600 {
				limit := 600
				for limit > 0 && !utf8.RuneStart(snippet[limit]) {
					limit--
				}
				snippet = snippet[:limit] + "..."
			}
			b.WriteString(snippet)
		}
		return b.String()
	default:
		return m.BodyText
	}
}

func fallbackDirectoryLayer(dirURI string, mats []store.MaterialRecord, layer string) string {
	prefix := strings.TrimRight(dirURI, "/") + "/"
	var files []openviking.DirectoryEntry
	subdirSet := make(map[string]struct{})

	for _, m := range mats {
		u := strings.TrimRight(strings.TrimSpace(m.VikingURI), "/")
		if !strings.HasPrefix(u, prefix) {
			continue
		}
		rel := strings.TrimPrefix(u, prefix)
		if idx := strings.IndexByte(rel, '/'); idx >= 0 {
			subdirSet[rel[:idx]] = struct{}{}
		} else {
			files = append(files, openviking.DirectoryEntry{
				URI:           m.VikingURI,
				Title:         m.Title,
				Zone:          string(m.Zone),
				SourceVersion: m.SourceVersion,
			})
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].URI < files[j].URI })
	subdirs := make([]string, 0, len(subdirSet))
	for s := range subdirSet {
		subdirs = append(subdirs, s)
	}
	sort.Strings(subdirs)

	relDir := strings.TrimPrefix(dirURI, "viking://resources/")
	if dirURI == "viking://resources" {
		relDir = ""
	}
	if layer == "l0" {
		return openviking.BuildDirectoryAbstract(relDir, len(files), subdirs)
	}
	return openviking.BuildDirectoryOverview(dirURI, relDir, files, subdirs)
}

func parseBuiltinSkillItems() []ContextSkillItem {
	rawSkills := openviking.BuiltinSkills()
	out := make([]ContextSkillItem, 0, len(rawSkills))
	for _, md := range rawSkills {
		name, desc := parseSkillFrontmatter(md)
		if name == "" {
			name = "skill"
		}
		out = append(out, ContextSkillItem{
			URI:         "viking://agent/skills/" + name + "/SKILL.md",
			Name:        name,
			Description: desc,
			Content:     md,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func buildBuiltinSkillsTree(rootURI string) []ContextTreeNode {
	items := parseBuiltinSkillItems()
	out := make([]ContextTreeNode, 0, len(items))
	for _, sk := range items {
		if rootURI != "viking://agent/skills" && !strings.HasPrefix(sk.URI, rootURI+"/") && sk.URI != rootURI {
			continue
		}
		out = append(out, ContextTreeNode{
			URI:      sk.URI,
			Name:     sk.Name,
			IsDir:    false,
			Abstract: sk.Description,
		})
	}
	return out
}

func parseSkillFrontmatter(md string) (name, description string) {
	lines := strings.Split(strings.TrimSpace(md), "\n")
	if len(lines) < 3 || strings.TrimSpace(lines[0]) != "---" {
		return "", ""
	}
	for i := 1; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if line == "---" {
			break
		}
		if strings.HasPrefix(line, "name:") {
			name = strings.TrimSpace(strings.TrimPrefix(line, "name:"))
		} else if strings.HasPrefix(line, "description:") {
			description = strings.TrimSpace(strings.TrimPrefix(line, "description:"))
		}
	}
	return name, description
}

// isErrForbiddenURI оставлен как явная проверка в тестах.
func isErrForbiddenURI(err error) bool {
	return errors.Is(err, openviking.ErrForbiddenURI)
}
