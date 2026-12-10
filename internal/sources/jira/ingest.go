package jira

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/security"
)

// ErrSecretBlocked is returned when fail-closed secret scanning blocks a Jira ticket.
var ErrSecretBlocked = errors.New("jira ingest blocked: secret detected")

// ServerConfig configures server-side read-only Jira trigger ingestion in ctx-serve.
type ServerConfig = Config

// ServerTrigger defines explicit read-only Jira fetch parameters (issue keys or JQL).
type ServerTrigger struct {
	TargetIDs []string
	JQL       string
	MaxItems  int
}

// IngestItem is a normalized read-only Jira ticket ready for proposal creation.
type IngestItem struct {
	ExternalKey string
	TicketKey   string
	Summary     string
	Status      string
	Markdown    string
	Provenance  map[string]string
}

// FormatIssueMarkdown renders a Jira issue (key, summary, status, description, comments)
// into Markdown with explicit provenance metadata.
func FormatIssueMarkdown(issue Issue) string {
	key := strings.TrimSpace(issue.Key)
	summary := strings.TrimSpace(issue.Fields.Summary)
	if summary == "" {
		summary = "(no summary)"
	}
	status := strings.TrimSpace(issue.Fields.Status.Name)
	if status == "" {
		status = "Unknown"
	}
	description := strings.TrimSpace(issue.Fields.Description)

	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("source: jira\n")
	b.WriteString("trust_level: external_evidence\n")
	fmt.Fprintf(&b, "ticket_key: %s\n", key)
	b.WriteString("---\n\n")

	fmt.Fprintf(&b, "# %s: %s\n\n", key, summary)
	fmt.Fprintf(&b, "- Source: Jira\n")
	fmt.Fprintf(&b, "- Ticket Key: %s\n", key)
	fmt.Fprintf(&b, "- Status: %s\n", status)
	fmt.Fprintf(&b, "- Trust Level: external_evidence\n\n")

	b.WriteString("## Description\n\n")
	if description != "" {
		b.WriteString(description)
		b.WriteString("\n")
	} else {
		b.WriteString("(empty)\n")
	}

	if len(issue.Fields.Comment.Comments) > 0 {
		b.WriteString("\n## Comments\n\n")
		for _, c := range issue.Fields.Comment.Comments {
			author := strings.TrimSpace(c.Author.DisplayName)
			if author == "" {
				author = strings.TrimSpace(c.Author.Name)
			}
			if author == "" {
				author = "unknown"
			}
			created := strings.TrimSpace(c.Created)
			if created != "" {
				fmt.Fprintf(&b, "### %s (%s)\n\n", author, created)
			} else {
				fmt.Fprintf(&b, "### %s\n\n", author)
			}
			b.WriteString(strings.TrimSpace(c.Body))
			b.WriteString("\n\n")
		}
	}

	return b.String()
}

func buildIngestItem(issue Issue, markdown string) IngestItem {
	key := strings.TrimSpace(issue.Key)
	summary := strings.TrimSpace(issue.Fields.Summary)
	if summary == "" {
		summary = "(no summary)"
	}
	status := strings.TrimSpace(issue.Fields.Status.Name)
	return IngestItem{
		ExternalKey: "jira:" + key,
		TicketKey:   key,
		Summary:     summary,
		Status:      status,
		Markdown:    markdown,
		Provenance: map[string]string{
			"source":      "jira",
			"trust_level": "external_evidence",
			"ticket_key":  key,
		},
	}
}

// IngestIssue fetches a single Jira issue by key, formats it to Markdown with provenance,
// and runs fail-closed secret scanning and PII masking via scanner.SanitizeForIngestion.
func IngestIssue(ctx context.Context, client *Client, scanner *security.Scanner, key string) (*IngestItem, error) {
	if client == nil {
		return nil, errors.New("jira client is required")
	}
	if scanner == nil {
		return nil, errors.New("secret scanner unavailable")
	}
	issue, err := client.GetIssue(ctx, key)
	if err != nil {
		return nil, err
	}
	rawMD := FormatIssueMarkdown(*issue)
	sanitized, findings := scanner.SanitizeForIngestion(rawMD)
	if len(findings) > 0 {
		return nil, fmt.Errorf("%w (%s)", ErrSecretBlocked, findings[0].RuleID)
	}
	item := buildIngestItem(*issue, sanitized)
	return &item, nil
}

// IngestJQL fetches Jira issues via JQL, formats them to Markdown with provenance,
// and runs fail-closed secret scanning and PII masking via scanner.SanitizeForIngestion.
func IngestJQL(ctx context.Context, client *Client, scanner *security.Scanner, jql string, maxResults int) ([]IngestItem, error) {
	if client == nil {
		return nil, errors.New("jira client is required")
	}
	if scanner == nil {
		return nil, errors.New("secret scanner unavailable")
	}
	issues, err := client.SearchIssues(ctx, jql, maxResults)
	if err != nil {
		return nil, err
	}
	out := make([]IngestItem, 0, len(issues))
	for _, issue := range issues {
		rawMD := FormatIssueMarkdown(issue)
		sanitized, findings := scanner.SanitizeForIngestion(rawMD)
		if len(findings) > 0 {
			return nil, fmt.Errorf("%w (%s)", ErrSecretBlocked, findings[0].RuleID)
		}
		out = append(out, buildIngestItem(issue, sanitized))
	}
	return out, nil
}

// ServerTriggerIngest fetches explicitly targeted Jira issues (by TargetIDs or JQL) in read-only mode
// and returns normalized items ready for security scanning and proposal creation in connectors_worker.
func ServerTriggerIngest(ctx context.Context, cfg ServerConfig, trigger ServerTrigger) ([]IngestItem, error) {
	if len(trigger.TargetIDs) == 0 && strings.TrimSpace(trigger.JQL) == "" {
		return nil, errors.New("jira trigger requires target_ids or jql")
	}
	client, err := NewClient(cfg)
	if err != nil {
		return nil, err
	}

	limit := trigger.MaxItems
	if limit <= 0 {
		limit = defaultJiraMaxResults
	}
	if limit > hardJiraMaxResults {
		limit = hardJiraMaxResults
	}

	var issues []Issue
	if len(trigger.TargetIDs) > 0 {
		for _, id := range trigger.TargetIDs {
			if len(issues) >= limit {
				break
			}
			id = strings.TrimSpace(id)
			if id == "" {
				continue
			}
			issue, err := client.GetIssue(ctx, id)
			if err != nil {
				return nil, err
			}
			issues = append(issues, *issue)
		}
	} else {
		found, err := client.SearchIssues(ctx, trigger.JQL, limit)
		if err != nil {
			return nil, err
		}
		issues = append(issues, found...)
	}

	out := make([]IngestItem, 0, len(issues))
	for _, issue := range issues {
		out = append(out, buildIngestItem(issue, FormatIssueMarkdown(issue)))
	}
	return out, nil
}
