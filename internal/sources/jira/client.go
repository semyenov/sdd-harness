package jira

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	defaultJiraAPIVersion = "2"
	defaultJiraMaxResults = 20
	hardJiraMaxResults    = 100
	maxJiraBodyBytes      = 8 << 20
)

// Config configures the read-only Jira REST API client.
type Config struct {
	BaseURL    string       `json:"-"`
	Token      string       `json:"-"` // Bearer PAT
	Username   string       `json:"-"` // Basic Auth username
	Password   string       `json:"-"` // Basic Auth password / API token
	CAPEMPath  string       `json:"-"` // Optional custom root CA PEM path
	APIVersion string       `json:"-"` // Optional Jira REST API version ("2" or "3", default "2")
	HTTPClient *http.Client `json:"-"` // Optional custom HTTP client
}

// Client is a strictly read-only Jira REST API client using pure Go net/http.
type Client struct {
	baseURL    string
	apiVersion string
	token      string
	username   string
	password   string
	httpClient *http.Client
}

// Issue represents a Jira issue returned by /rest/api/{version}/issue/{key} or /search.
type Issue struct {
	ID     string      `json:"id"`
	Key    string      `json:"key"`
	Self   string      `json:"self"`
	Fields IssueFields `json:"fields"`
}

// IssueFields holds the core fields of a Jira issue.
type IssueFields struct {
	Summary     string      `json:"summary"`
	Description string      `json:"description"`
	Status      IssueStatus `json:"status"`
	Comment     CommentList `json:"comment"`
}

// IssueStatus represents the workflow status of a Jira issue.
type IssueStatus struct {
	Name string `json:"name"`
}

// CommentList wraps Jira issue comments.
type CommentList struct {
	Comments []Comment `json:"comments"`
}

// Comment represents a single comment on a Jira issue.
type Comment struct {
	ID      string      `json:"id"`
	Author  CommentUser `json:"author"`
	Body    string      `json:"body"`
	Created string      `json:"created"`
}

// CommentUser represents the author of a Jira comment.
type CommentUser struct {
	DisplayName string `json:"displayName"`
	Name        string `json:"name"`
}

// NewClient constructs a read-only Jira REST API client (TLS 1.2+, optional custom CA).
func NewClient(cfg Config) (*Client, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		return nil, errors.New("jira base_url is required")
	}
	apiVersion := strings.TrimSpace(cfg.APIVersion)
	if apiVersion == "" {
		apiVersion = defaultJiraAPIVersion
	}
	if apiVersion != "2" && apiVersion != "3" {
		return nil, fmt.Errorf("unsupported jira api_version %q (expected \"2\" or \"3\")", apiVersion)
	}

	httpClient := cfg.HTTPClient
	if httpClient == nil {
		var err error
		httpClient, err = newHTTPClient(cfg.CAPEMPath)
		if err != nil {
			return nil, err
		}
	}

	return &Client{
		baseURL:    baseURL,
		apiVersion: apiVersion,
		token:      strings.TrimSpace(cfg.Token),
		username:   strings.TrimSpace(cfg.Username),
		password:   cfg.Password,
		httpClient: httpClient,
	}, nil
}

// GetIssue fetches a single Jira issue by key using HTTP GET.
func (c *Client) GetIssue(ctx context.Context, key string) (*Issue, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, errors.New("jira issue key is required")
	}
	targetURL := fmt.Sprintf("%s/rest/api/%s/issue/%s", c.baseURL, c.apiVersion, url.PathEscape(key))
	body, err := c.doGet(ctx, targetURL)
	if err != nil {
		return nil, err
	}
	var issue Issue
	if err := json.Unmarshal(body, &issue); err != nil {
		return nil, fmt.Errorf("decode jira issue %s: %w", key, err)
	}
	if strings.TrimSpace(issue.Key) == "" {
		issue.Key = key
	}
	return &issue, nil
}

// SearchIssues fetches Jira issues matching a JQL query using HTTP GET.
func (c *Client) SearchIssues(ctx context.Context, jql string, maxResults int) ([]Issue, error) {
	jql = strings.TrimSpace(jql)
	if jql == "" {
		return nil, errors.New("jira jql query is required")
	}
	limit := maxResults
	if limit <= 0 {
		limit = defaultJiraMaxResults
	}
	if limit > hardJiraMaxResults {
		limit = hardJiraMaxResults
	}

	q := url.Values{}
	q.Set("jql", jql)
	q.Set("maxResults", strconv.Itoa(limit))
	targetURL := fmt.Sprintf("%s/rest/api/%s/search?%s", c.baseURL, c.apiVersion, q.Encode())

	body, err := c.doGet(ctx, targetURL)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Issues []Issue `json:"issues"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode jira search results: %w", err)
	}
	if len(resp.Issues) > limit {
		resp.Issues = resp.Issues[:limit]
	}
	return resp.Issues, nil
}

func (c *Client) doGet(ctx context.Context, targetURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	} else if c.username != "" {
		req.SetBasicAuth(c.username, c.password)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxJiraBodyBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("jira server HTTP %d", resp.StatusCode)
	}
	return body, nil
}

func newHTTPClient(caPEMPath string) (*http.Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if strings.TrimSpace(caPEMPath) != "" {
		pemBytes, err := os.ReadFile(caPEMPath)
		if err != nil {
			return nil, fmt.Errorf("read custom CA %q: %w", caPEMPath, err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pemBytes) {
			return nil, fmt.Errorf("no valid certificates in %q", caPEMPath)
		}
		tlsCfg.RootCAs = pool
	}
	transport.TLSClientConfig = tlsCfg
	return &http.Client{Timeout: 20 * time.Second, Transport: transport}, nil
}
