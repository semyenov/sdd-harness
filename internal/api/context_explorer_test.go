package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type fakeOVBrowser struct {
	treeNodes []openviking.TreeNode
	listNodes []openviking.TreeNode
	layers    map[string]string
	err       error
}

func (f fakeOVBrowser) Health(context.Context) error { return f.err }
func (f fakeOVBrowser) PutResource(context.Context, string, string, string, map[string]any) error {
	return f.err
}
func (f fakeOVBrowser) Tree(_ context.Context, uri string, _ int) ([]openviking.TreeNode, error) {
	if _, err := openviking.ValidateReadURI(uri); err != nil {
		return nil, err
	}
	if f.err != nil {
		return nil, f.err
	}
	return f.treeNodes, nil
}
func (f fakeOVBrowser) List(_ context.Context, uri string) ([]openviking.TreeNode, error) {
	if _, err := openviking.ValidateReadURI(uri); err != nil {
		return nil, err
	}
	if f.err != nil {
		return nil, f.err
	}
	return f.listNodes, nil
}
func (f fakeOVBrowser) ReadLayer(_ context.Context, uri string, layer string) (string, error) {
	if _, err := openviking.ValidateReadURI(uri); err != nil {
		return "", err
	}
	if f.err != nil {
		return "", f.err
	}
	if v, ok := f.layers[layer+":"+uri]; ok {
		return v, nil
	}
	return "content:" + layer + ":" + uri, nil
}

func TestContextExplorerOpenVikingAndFallbackAndURIBlocking(t *testing.T) {
	fakeOV := fakeOVBrowser{
		treeNodes: []openviking.TreeNode{
			{
				URI:      "viking://resources/specs",
				Name:     "specs",
				IsDir:    true,
				Abstract: "Specs dir",
				Children: []openviking.TreeNode{
					{URI: "viking://resources/specs/auth/spec.md", Name: "spec.md", IsDir: false},
				},
			},
		},
		listNodes: []openviking.TreeNode{
			{URI: "viking://agent/skills/openspec-authoring", Name: "openspec-authoring", IsDir: true},
		},
		layers: map[string]string{
			"l1:viking://resources/specs":                              "# Specs Overview",
			"l2:viking://agent/skills/openspec-authoring/SKILL.md":     "---\nname: openspec-authoring\ndescription: Author specs\n---\n# Skill",
		},
	}
	ts, repo := setupWebAPITestServer(t, func(d *Dependencies) {
		d.OV = fakeOV
	})
	ctx := context.Background()
	mat, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey:   "openspec/specs/auth/spec.md",
		Zone:          contracts.ZoneConfirmed,
		VikingURI:     "viking://resources/specs/auth/spec.md",
		Title:         "Auth Spec",
		BodyText:      "# Auth Full Markdown",
		SourceVersion: "c1",
	})

	// 1. Live OpenViking tree обогащается material_id из Postgres.
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/context/tree?uri=viking://resources&depth=3", nil)
	req.Header.Set("Authorization", "Bearer tok-viewer")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("get context tree: %v", err)
	}
	var treeBody struct {
		Source   string            `json:"source"`
		Degraded bool              `json:"degraded"`
		Nodes    []ContextTreeNode `json:"nodes"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&treeBody)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || treeBody.Source != "openviking" || treeBody.Degraded {
		t.Fatalf("unexpected live tree response: status=%d body=%+v", resp.StatusCode, treeBody)
	}
	if len(treeBody.Nodes) != 1 || len(treeBody.Nodes[0].Children) != 1 || treeBody.Nodes[0].Children[0].MaterialID != mat.ID {
		t.Fatalf("expected enriched material_id=%s, got %+v", mat.ID, treeBody.Nodes)
	}

	// 2. Live OpenViking layer L1 и L2 на директории (читает L1 overview без ложного degraded) и skills.
	for _, layer := range []string{"l1", "l2"} {
		nodeReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/context/node?uri=viking://resources/specs&layer="+layer, nil)
		nodeReq.Header.Set("Authorization", "Bearer tok-viewer")
		nodeResp, _ := http.DefaultClient.Do(nodeReq)
		var nodeBody struct {
			Source   string `json:"source"`
			Degraded bool   `json:"degraded"`
			Content  string `json:"content"`
		}
		_ = json.NewDecoder(nodeResp.Body).Decode(&nodeBody)
		_ = nodeResp.Body.Close()
		if nodeResp.StatusCode != http.StatusOK || nodeBody.Degraded || nodeBody.Content != "# Specs Overview" {
			t.Fatalf("unexpected dir node (%s) response: %+v", layer, nodeBody)
		}
	}

	skillsReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/context/skills", nil)
	skillsReq.Header.Set("Authorization", "Bearer tok-viewer")
	skillsResp, _ := http.DefaultClient.Do(skillsReq)
	var skillsBody struct {
		Source string             `json:"source"`
		Skills []ContextSkillItem `json:"skills"`
	}
	_ = json.NewDecoder(skillsResp.Body).Decode(&skillsBody)
	_ = skillsResp.Body.Close()
	if skillsResp.StatusCode != http.StatusOK || skillsBody.Source != "openviking" || len(skillsBody.Skills) != 1 {
		t.Fatalf("unexpected skills response: %+v", skillsBody)
	}

	// 3. Приватный URI и path traversal блокируются с 403.
	for _, badURI := range []string{"viking://user/admin/memories", "viking://resources/../system/secret"} {
		badReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/context/tree?uri="+badURI, nil)
		badReq.Header.Set("Authorization", "Bearer tok-admin")
		badResp, _ := http.DefaultClient.Do(badReq)
		_ = badResp.Body.Close()
		if badResp.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 for %q, got %d", badURI, badResp.StatusCode)
		}
	}

	// 4. Fallback на PostgreSQL при недоступном OpenViking.
	tsDown, repoDown := setupWebAPITestServer(t, func(d *Dependencies) {
		d.OV = fakeOVBrowser{err: errors.New("503 unavailable")}
	})
	_, _, _ = repoDown.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey:   "openspec/specs/auth/spec.md",
		Zone:          contracts.ZoneConfirmed,
		VikingURI:     "viking://resources/specs/auth/spec.md",
		Title:         "Auth Spec",
		BodyText:      "# Fallback L2 Content\n" + strings.Repeat("Кириллический текст для проверки L1. ", 40),
		SourceVersion: "c1",
	})
	fbReq, _ := http.NewRequest(http.MethodGet, tsDown.URL+"/api/v1/context/tree?uri=viking://resources&depth=4", nil)
	fbReq.Header.Set("Authorization", "Bearer tok-viewer")
	fbResp, _ := http.DefaultClient.Do(fbReq)
	var fbTree struct {
		Source   string            `json:"source"`
		Degraded bool              `json:"degraded"`
		Nodes    []ContextTreeNode `json:"nodes"`
	}
	_ = json.NewDecoder(fbResp.Body).Decode(&fbTree)
	_ = fbResp.Body.Close()
	if fbResp.StatusCode != http.StatusOK || fbTree.Source != "postgres_fallback" || !fbTree.Degraded || len(fbTree.Nodes) == 0 {
		t.Fatalf("expected postgres_fallback tree, got status=%d body=%+v", fbResp.StatusCode, fbTree)
	}

	fbNodeReq, _ := http.NewRequest(http.MethodGet, tsDown.URL+"/api/v1/context/node?uri=viking://resources/specs/auth/spec.md&layer=l2", nil)
	fbNodeReq.Header.Set("Authorization", "Bearer tok-viewer")
	fbNodeResp, _ := http.DefaultClient.Do(fbNodeReq)
	var fbNode struct {
		Source   string `json:"source"`
		Degraded bool   `json:"degraded"`
		Content  string `json:"content"`
	}
	_ = json.NewDecoder(fbNodeResp.Body).Decode(&fbNode)
	_ = fbNodeResp.Body.Close()
	if fbNodeResp.StatusCode != http.StatusOK || !fbNode.Degraded || !strings.Contains(fbNode.Content, "Fallback L2 Content") {
		t.Fatalf("expected postgres_fallback L2 content, got %+v", fbNode)
	}

	// Fallback L1 на длинном кириллическом материале без TOC дает валидный UTF-8.
	fbL1Req, _ := http.NewRequest(http.MethodGet, tsDown.URL+"/api/v1/context/node?uri=viking://resources/specs/auth/spec.md&layer=l1", nil)
	fbL1Req.Header.Set("Authorization", "Bearer tok-viewer")
	fbL1Resp, _ := http.DefaultClient.Do(fbL1Req)
	var fbL1 struct {
		Content string `json:"content"`
	}
	_ = json.NewDecoder(fbL1Resp.Body).Decode(&fbL1)
	_ = fbL1Resp.Body.Close()
	if fbL1Resp.StatusCode != http.StatusOK || !utf8.ValidString(fbL1.Content) {
		t.Fatalf("expected valid UTF-8 in L1 fallback, status=%d", fbL1Resp.StatusCode)
	}

	// Fallback корня viking://agent/skills возвращает 200 со списком встроенных навыков.
	fbSkillsNodeReq, _ := http.NewRequest(http.MethodGet, tsDown.URL+"/api/v1/context/node?uri=viking://agent/skills&layer=l1", nil)
	fbSkillsNodeReq.Header.Set("Authorization", "Bearer tok-viewer")
	fbSkillsNodeResp, _ := http.DefaultClient.Do(fbSkillsNodeReq)
	_ = fbSkillsNodeResp.Body.Close()
	if fbSkillsNodeResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for viking://agent/skills root fallback, got %d", fbSkillsNodeResp.StatusCode)
	}
}
