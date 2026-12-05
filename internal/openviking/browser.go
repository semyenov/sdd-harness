package openviking

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
)

// ErrForbiddenURI возвращается при попытке обратиться к запрещенному или некорректному viking:// URI.
var ErrForbiddenURI = errors.New("forbidden or invalid viking URI")

// TreeNode представляет один узел дерева виртуальной ФС OpenViking.
type TreeNode struct {
	URI      string     `json:"uri"`
	Name     string     `json:"name"`
	IsDir    bool       `json:"is_dir"`
	Abstract string     `json:"abstract,omitempty"`
	Children []TreeNode `json:"children,omitempty"`
}

// Browser -- опциональный read-only интерфейс для навигации по дереву и слоям L0/L1/L2 OpenViking.
type Browser interface {
	Tree(ctx context.Context, uri string, levelLimit int) ([]TreeNode, error)
	List(ctx context.Context, uri string) ([]TreeNode, error)
	ReadLayer(ctx context.Context, uri string, layer string) (string, error)
}

// ValidateResourceURI проверяет, что URI строго находится внутри viking://resources.
func ValidateResourceURI(raw string) (string, error) {
	clean, err := normalizeAndCheckURI(raw)
	if err != nil {
		return "", err
	}
	if clean == "viking://resources" || strings.HasPrefix(clean, "viking://resources/") {
		return clean, nil
	}
	return "", fmt.Errorf("%w: %q must be under viking://resources", ErrForbiddenURI, raw)
}

// ValidateReadURI проверяет, что URI разрешен для read-only просмотра в Web UI
// (только viking://resources и viking://agent/skills).
func ValidateReadURI(raw string) (string, error) {
	clean, err := normalizeAndCheckURI(raw)
	if err != nil {
		return "", err
	}
	if clean == "viking://resources" || strings.HasPrefix(clean, "viking://resources/") ||
		clean == "viking://agent/skills" || strings.HasPrefix(clean, "viking://agent/skills/") {
		return clean, nil
	}
	return "", fmt.Errorf("%w: %q is outside allowed prefixes", ErrForbiddenURI, raw)
}

func normalizeAndCheckURI(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if !strings.HasPrefix(s, "viking://") {
		return "", fmt.Errorf("%w: missing viking:// scheme", ErrForbiddenURI)
	}
	if strings.ContainsAny(s, "\\\x00\r\n%?#") {
		return "", fmt.Errorf("%w: invalid characters", ErrForbiddenURI)
	}
	rest := strings.TrimPrefix(s, "viking://")
	rest = strings.TrimRight(rest, "/")
	if rest == "" {
		return "", fmt.Errorf("%w: root viking:// is not allowed", ErrForbiddenURI)
	}
	parts := strings.Split(rest, "/")
	for _, seg := range parts {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("%w: path traversal or empty segment", ErrForbiddenURI)
		}
	}
	return "viking://" + strings.Join(parts, "/"), nil
}

// Tree читает иерархическое дерево из OpenViking GET /api/v1/fs/tree.
func (c *Client) Tree(ctx context.Context, uri string, levelLimit int) ([]TreeNode, error) {
	cleanURI, err := ValidateReadURI(uri)
	if err != nil {
		return nil, err
	}
	if c.baseURL == "" {
		return nil, errors.New("openviking baseURL is empty")
	}
	if levelLimit <= 0 {
		levelLimit = 3
	}
	if levelLimit > 6 {
		levelLimit = 6
	}
	q := url.Values{}
	q.Set("uri", cleanURI)
	q.Set("level_limit", fmt.Sprintf("%d", levelLimit))
	q.Set("include_abstract", "true")

	body, err := c.doReadGET(ctx, "/api/v1/fs/tree?"+q.Encode())
	if err != nil {
		return nil, err
	}
	return decodeTreeNodes(body, cleanURI)
}

// List читает содержимое каталога из OpenViking GET /api/v1/fs/ls.
func (c *Client) List(ctx context.Context, uri string) ([]TreeNode, error) {
	cleanURI, err := ValidateReadURI(uri)
	if err != nil {
		return nil, err
	}
	if c.baseURL == "" {
		return nil, errors.New("openviking baseURL is empty")
	}
	q := url.Values{}
	q.Set("uri", cleanURI)

	body, err := c.doReadGET(ctx, "/api/v1/fs/ls?"+q.Encode())
	if err != nil {
		return nil, err
	}
	return decodeTreeNodes(body, cleanURI)
}

// ReadLayer читает слой l0 (abstract), l1 (overview) или l2 (read) из OpenViking.
func (c *Client) ReadLayer(ctx context.Context, uri string, layer string) (string, error) {
	cleanURI, err := ValidateReadURI(uri)
	if err != nil {
		return "", err
	}
	if c.baseURL == "" {
		return "", errors.New("openviking baseURL is empty")
	}
	var endpoint string
	switch strings.ToLower(strings.TrimSpace(layer)) {
	case "l0", "abstract":
		endpoint = "/api/v1/content/abstract"
	case "l1", "overview":
		endpoint = "/api/v1/content/overview"
	case "l2", "read", "":
		endpoint = "/api/v1/content/read"
	default:
		return "", fmt.Errorf("unsupported context layer %q", layer)
	}

	q := url.Values{}
	q.Set("uri", cleanURI)
	body, err := c.doReadGET(ctx, endpoint+"?"+q.Encode())
	if err != nil {
		return "", err
	}
	return decodeTextContent(body)
}

func (c *Client) doReadGET(ctx context.Context, pathWithQuery string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+pathWithQuery, nil)
	if err != nil {
		return nil, err
	}
	c.applyAuth(req)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		msg := strings.TrimSpace(string(body))
		if len(msg) > 256 {
			msg = msg[:256]
		}
		return nil, fmt.Errorf("openviking GET %s: HTTP %d: %s", pathWithQuery, resp.StatusCode, msg)
	}
	return body, nil
}

type rawOVNode struct {
	URI      string      `json:"uri"`
	Path     string      `json:"path"`
	Name     string      `json:"name"`
	IsDir    *bool       `json:"is_dir"`
	Type     string      `json:"type"`
	Abstract string      `json:"abstract"`
	Summary  string      `json:"summary"`
	Children []rawOVNode `json:"children"`
}

func decodeTreeNodes(body []byte, parentURI string) ([]TreeNode, error) {
	var envelope struct {
		Result json.RawMessage `json:"result"`
		Nodes  []rawOVNode     `json:"nodes"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, fmt.Errorf("decode openviking tree: %w", err)
	}
	raw := envelope.Result
	if len(raw) == 0 && len(envelope.Nodes) > 0 {
		return convertRawNodes(envelope.Nodes, parentURI), nil
	}
	if len(raw) == 0 {
		return []TreeNode{}, nil
	}

	var list []rawOVNode
	if err := json.Unmarshal(raw, &list); err == nil {
		return convertRawNodes(list, parentURI), nil
	}
	var obj struct {
		Nodes    []rawOVNode `json:"nodes"`
		Entries  []rawOVNode `json:"entries"`
		Items    []rawOVNode `json:"items"`
		Children []rawOVNode `json:"children"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil {
		switch {
		case len(obj.Nodes) > 0:
			return convertRawNodes(obj.Nodes, parentURI), nil
		case len(obj.Entries) > 0:
			return convertRawNodes(obj.Entries, parentURI), nil
		case len(obj.Items) > 0:
			return convertRawNodes(obj.Items, parentURI), nil
		case len(obj.Children) > 0:
			return convertRawNodes(obj.Children, parentURI), nil
		}
		return []TreeNode{}, nil
	}
	return []TreeNode{}, nil
}

func convertRawNodes(in []rawOVNode, parentURI string) []TreeNode {
	out := make([]TreeNode, 0, len(in))
	for _, n := range in {
		u := strings.TrimRight(strings.TrimSpace(n.URI), "/")
		if u == "" && n.Path != "" {
			p := strings.Trim(n.Path, "/")
			if strings.HasPrefix(p, "viking://") {
				u = p
			} else {
				u = strings.TrimRight(parentURI, "/") + "/" + p
			}
		}
		if u == "" && n.Name != "" {
			u = strings.TrimRight(parentURI, "/") + "/" + strings.Trim(n.Name, "/")
		}
		if u == "" {
			continue
		}
		name := strings.TrimSpace(n.Name)
		if name == "" {
			name = path.Base(strings.TrimPrefix(u, "viking://"))
		}
		// Скрытые служебные файлы .abstract.md / .overview.md не показываем как обычные документы дерева.
		if strings.HasPrefix(name, ".") {
			continue
		}
		isDir := false
		if n.IsDir != nil {
			isDir = *n.IsDir
		} else if strings.EqualFold(n.Type, "dir") || strings.EqualFold(n.Type, "directory") || len(n.Children) > 0 {
			isDir = true
		}
		abs := strings.TrimSpace(n.Abstract)
		if abs == "" {
			abs = strings.TrimSpace(n.Summary)
		}
		node := TreeNode{
			URI:      u,
			Name:     name,
			IsDir:    isDir,
			Abstract: abs,
		}
		if len(n.Children) > 0 {
			node.Children = convertRawNodes(n.Children, u)
		}
		out = append(out, node)
	}
	return out
}

func decodeTextContent(body []byte) (string, error) {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return "", nil
	}
	var env struct {
		Result  json.RawMessage `json:"result"`
		Content string          `json:"content"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		// Если OpenViking вернул чистый текст.
		return string(body), nil
	}
	if len(env.Result) > 0 {
		var s string
		if err := json.Unmarshal(env.Result, &s); err == nil {
			return s, nil
		}
		var obj struct {
			Content  string `json:"content"`
			Abstract string `json:"abstract"`
			Overview string `json:"overview"`
			Text     string `json:"text"`
		}
		if err := json.Unmarshal(env.Result, &obj); err == nil {
			switch {
			case obj.Content != "":
				return obj.Content, nil
			case obj.Overview != "":
				return obj.Overview, nil
			case obj.Abstract != "":
				return obj.Abstract, nil
			case obj.Text != "":
				return obj.Text, nil
			}
		}
	}
	return env.Content, nil
}
