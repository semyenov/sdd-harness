package contracts

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	// ErrInvalidURLSegment indicates a malformed project_id or repo_slug URL segment.
	ErrInvalidURLSegment = errors.New("invalid URL segment")
	// ErrReservedProjectSegment indicates a project_id collides with a Level-1 reserved platform route.
	ErrReservedProjectSegment = fmt.Errorf("%w: reserved project segment", ErrInvalidURLSegment)
	// ErrReservedRepoSegment indicates a repo_slug collides with a Level-2 reserved project sub-route.
	ErrReservedRepoSegment = fmt.Errorf("%w: reserved repository segment", ErrInvalidURLSegment)
	// ErrInvalidURLIdentifier indicates an invalid leaf URL identifier or non-positive revision number.
	ErrInvalidURLIdentifier = errors.New("invalid URL identifier")
	// ErrInvalidBaseURL indicates a malformed or unsafe public base URL.
	ErrInvalidBaseURL = errors.New("invalid base URL")
)

var (
	reURLSlugSegment = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

	reservedProjectSegments = map[string]struct{}{
		"api":          {},
		"mcp":          {},
		"assets":       {},
		"inbox":        {},
		"tasks":        {},
		"specs":        {},
		"adrs":         {},
		"architecture": {},
		"proposals":    {},
		"pages":        {},
		"reviews":      {},
		"review":       {},
		"agents":       {},
		"leases":       {},
		"handoffs":     {},
		"events":       {},
		"timeline":     {},
		"team":         {},
		"ui":           {},
		"docs":         {},
		"schemas":      {},
		"downloads":    {},
		"health":       {},
		"projects":     {},
		"login":        {},
		"logout":       {},
		"static":       {},
		"search":       {},
		"settings":     {},
		"install.sh":   {},
		"install.ps1":  {},
		"openapi.json": {},
		"openapi.yaml": {},
	}

	reservedRepoSegments = map[string]struct{}{
		"tasks":        {},
		"specs":        {},
		"adrs":         {},
		"architecture": {},
		"proposals":    {},
		"pages":        {},
		"reviews":      {},
		"review":       {},
		"agents":       {},
		"leases":       {},
		"handoffs":     {},
		"events":       {},
		"timeline":     {},
		"search":       {},
		"settings":     {},
		"overview":     {},
	}
)

// IsReservedProjectSegment reports whether seg matches a Level-1 reserved platform route.
func IsReservedProjectSegment(seg string) bool {
	_, ok := reservedProjectSegments[seg]
	return ok
}

// ReservedProjectSegments returns a sorted copy of all Level-1 reserved project segments.
func ReservedProjectSegments() []string {
	out := make([]string, 0, len(reservedProjectSegments))
	for k := range reservedProjectSegments {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// IsReservedRepoSegment reports whether seg matches a Level-2 reserved project sub-route.
func IsReservedRepoSegment(seg string) bool {
	_, ok := reservedRepoSegments[seg]
	return ok
}

// ReservedRepoSegments returns a sorted copy of all Level-2 reserved repository segments.
func ReservedRepoSegments() []string {
	out := make([]string, 0, len(reservedRepoSegments))
	for k := range reservedRepoSegments {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func validateBaseSlugSegment(seg string) error {
	if seg == "" {
		return fmt.Errorf("%w: segment is empty", ErrInvalidURLSegment)
	}
	if strings.Contains(seg, "..") || strings.ContainsAny(seg, `/\% `) || strings.ContainsAny(seg, "\t\r\n") {
		return fmt.Errorf("%w: forbidden characters in %q", ErrInvalidURLSegment, seg)
	}
	if !reURLSlugSegment.MatchString(seg) {
		return fmt.Errorf("%w: %q does not match ^[a-z0-9][a-z0-9._-]{0,63}$", ErrInvalidURLSegment, seg)
	}
	return nil
}

// ValidateProjectSegment validates a Level-1 project URL segment against slug grammar and Level-1 reservations.
func ValidateProjectSegment(seg string) error {
	if err := validateBaseSlugSegment(seg); err != nil {
		return err
	}
	if IsReservedProjectSegment(seg) {
		return fmt.Errorf("%w: %q", ErrReservedProjectSegment, seg)
	}
	return nil
}

// ValidateRepoSlug validates a Level-2 repository URL segment against slug grammar and Level-2 reservations.
func ValidateRepoSlug(seg string) error {
	if err := validateBaseSlugSegment(seg); err != nil {
		return err
	}
	if IsReservedRepoSegment(seg) {
		return fmt.Errorf("%w: %q", ErrReservedRepoSegment, seg)
	}
	return nil
}

// DeriveRepoSlug extracts the lowercased final path segment from repoID without mutating collisions.
func DeriveRepoSlug(repoID string) string {
	s := strings.TrimSpace(repoID)
	s = strings.Trim(s, "/")
	if s == "" {
		return ""
	}
	if idx := strings.LastIndex(s, "/"); idx >= 0 {
		s = s[idx+1:]
	}
	return strings.ToLower(strings.TrimSpace(s))
}

// ValidateURLLeafIdentifier validates a single leaf path identifier (ticket_key, UUID, spec slug, ADR id).
func ValidateURLLeafIdentifier(raw string) (string, error) {
	if raw == "" || len(raw) > 128 {
		return "", fmt.Errorf("%w: identifier length out of range", ErrInvalidURLIdentifier)
	}
	if strings.TrimSpace(raw) != raw {
		return "", fmt.Errorf("%w: surrounding whitespace in %q", ErrInvalidURLIdentifier, raw)
	}
	if strings.Contains(raw, "..") || strings.ContainsAny(raw, `/\%?# `) {
		return "", fmt.Errorf("%w: forbidden characters in %q", ErrInvalidURLIdentifier, raw)
	}
	for _, r := range raw {
		if r < 0x21 || r == 0x7f {
			return "", fmt.Errorf("%w: control or whitespace character in %q", ErrInvalidURLIdentifier, raw)
		}
	}
	return url.PathEscape(raw), nil
}

func validateSpecRevision(revision int64) (string, error) {
	if revision < 1 {
		return "", fmt.Errorf("%w: revision must be >= 1, got %d", ErrInvalidURLIdentifier, revision)
	}
	return strconv.FormatInt(revision, 10), nil
}

// Global routes.

func URLInbox() string    { return "/inbox" }
func URLTeam() string     { return "/team" }
func URLProjects() string { return "/projects" }

// Project-scoped routes.

func URLProject(project string) (string, error) {
	if err := ValidateProjectSegment(project); err != nil {
		return "", err
	}
	return "/" + project, nil
}

func URLProjectTasks(project string) (string, error) {
	base, err := URLProject(project)
	if err != nil {
		return "", err
	}
	return base + "/tasks", nil
}

func URLProjectTask(project, taskKeyOrID string) (string, error) {
	base, err := URLProject(project)
	if err != nil {
		return "", err
	}
	id, err := ValidateURLLeafIdentifier(taskKeyOrID)
	if err != nil {
		return "", err
	}
	return base + "/tasks/" + id, nil
}

func URLProjectProposals(project string) (string, error) {
	base, err := URLProject(project)
	if err != nil {
		return "", err
	}
	return base + "/proposals", nil
}

func URLProjectProposal(project, id string) (string, error) {
	base, err := URLProject(project)
	if err != nil {
		return "", err
	}
	cleanID, err := ValidateURLLeafIdentifier(id)
	if err != nil {
		return "", err
	}
	return base + "/proposals/" + cleanID, nil
}

func URLProjectPage(project, id string) (string, error) {
	base, err := URLProject(project)
	if err != nil {
		return "", err
	}
	cleanID, err := ValidateURLLeafIdentifier(id)
	if err != nil {
		return "", err
	}
	return base + "/pages/" + cleanID, nil
}

func URLProjectReview(project, taskKeyOrID string) (string, error) {
	base, err := URLProject(project)
	if err != nil {
		return "", err
	}
	cleanID, err := ValidateURLLeafIdentifier(taskKeyOrID)
	if err != nil {
		return "", err
	}
	return base + "/reviews/" + cleanID, nil
}

func URLProjectADRs(project string) (string, error) {
	base, err := URLProject(project)
	if err != nil {
		return "", err
	}
	return base + "/adrs", nil
}

func URLProjectADR(project, id string) (string, error) {
	base, err := URLProject(project)
	if err != nil {
		return "", err
	}
	cleanID, err := ValidateURLLeafIdentifier(id)
	if err != nil {
		return "", err
	}
	return base + "/adrs/" + cleanID, nil
}

func URLProjectArchitecture(project string) (string, error) {
	base, err := URLProject(project)
	if err != nil {
		return "", err
	}
	return base + "/architecture", nil
}

func URLProjectSpecs(project string) (string, error) {
	base, err := URLProject(project)
	if err != nil {
		return "", err
	}
	return base + "/specs", nil
}

func URLProjectAgents(project string) (string, error) {
	base, err := URLProject(project)
	if err != nil {
		return "", err
	}
	return base + "/agents", nil
}

func URLProjectEvents(project string) (string, error) {
	base, err := URLProject(project)
	if err != nil {
		return "", err
	}
	return base + "/events", nil
}

func URLProjectTimeline(project string) (string, error) {
	base, err := URLProject(project)
	if err != nil {
		return "", err
	}
	return base + "/timeline", nil
}

// Repository-scoped routes.

func URLRepo(project, repo string) (string, error) {
	base, err := URLProject(project)
	if err != nil {
		return "", err
	}
	if err := ValidateRepoSlug(repo); err != nil {
		return "", err
	}
	return base + "/" + repo, nil
}

func URLRepoArchitecture(project, repo string) (string, error) {
	base, err := URLRepo(project, repo)
	if err != nil {
		return "", err
	}
	return base + "/architecture", nil
}

func URLRepoSpecs(project, repo string) (string, error) {
	base, err := URLRepo(project, repo)
	if err != nil {
		return "", err
	}
	return base + "/specs", nil
}

func URLRepoSpec(project, repo, slug string) (string, error) {
	base, err := URLRepo(project, repo)
	if err != nil {
		return "", err
	}
	cleanSlug, err := ValidateURLLeafIdentifier(slug)
	if err != nil {
		return "", err
	}
	return base + "/specs/" + cleanSlug, nil
}

func URLRepoSpecRevision(project, repo, slug string, revision int64) (string, error) {
	base, err := URLRepoSpec(project, repo, slug)
	if err != nil {
		return "", err
	}
	rev, err := validateSpecRevision(revision)
	if err != nil {
		return "", err
	}
	return base + "/revisions/" + rev, nil
}

func URLRepoADRs(project, repo string) (string, error) {
	base, err := URLRepo(project, repo)
	if err != nil {
		return "", err
	}
	return base + "/adrs", nil
}

func URLRepoADR(project, repo, id string) (string, error) {
	base, err := URLRepo(project, repo)
	if err != nil {
		return "", err
	}
	cleanID, err := ValidateURLLeafIdentifier(id)
	if err != nil {
		return "", err
	}
	return base + "/adrs/" + cleanID, nil
}

func URLRepoTasks(project, repo string) (string, error) {
	base, err := URLRepo(project, repo)
	if err != nil {
		return "", err
	}
	return base + "/tasks", nil
}

func URLRepoProposals(project, repo string) (string, error) {
	base, err := URLRepo(project, repo)
	if err != nil {
		return "", err
	}
	return base + "/proposals", nil
}

func URLRepoAgents(project, repo string) (string, error) {
	base, err := URLRepo(project, repo)
	if err != nil {
		return "", err
	}
	return base + "/agents", nil
}

func URLRepoEvents(project, repo string) (string, error) {
	base, err := URLRepo(project, repo)
	if err != nil {
		return "", err
	}
	return base + "/events", nil
}

// Global specifications without repo_name.

func URLGlobalSpec(slug string) (string, error) {
	cleanSlug, err := ValidateURLLeafIdentifier(slug)
	if err != nil {
		return "", err
	}
	return "/specs/" + cleanSlug, nil
}

func URLGlobalSpecRevision(slug string, revision int64) (string, error) {
	base, err := URLGlobalSpec(slug)
	if err != nil {
		return "", err
	}
	rev, err := validateSpecRevision(revision)
	if err != nil {
		return "", err
	}
	return base + "/revisions/" + rev, nil
}

// Polymorphic dispatchers.

// URLSpec routes repo-scoped specifications to /<project>/<repo>/specs/<slug>
// and global specifications (repo == "") to /specs/<slug>.
func URLSpec(project, repo, slug string) (string, error) {
	if repo == "" {
		return URLGlobalSpec(slug)
	}
	return URLRepoSpec(project, repo, slug)
}

// URLSpecRevision routes repo-scoped spec revisions to /<project>/<repo>/specs/<slug>/revisions/<n>
// and global spec revisions (repo == "") to /specs/<slug>/revisions/<n>.
func URLSpecRevision(project, repo, slug string, revision int64) (string, error) {
	if repo == "" {
		return URLGlobalSpecRevision(slug, revision)
	}
	return URLRepoSpecRevision(project, repo, slug, revision)
}

// URLADR routes platform ADRs to /<project>/adrs/<id> and service ADRs to /<project>/<repo>/adrs/<id>.
func URLADR(project, repo string, scope ADRScope, id string) (string, error) {
	switch scope {
	case ADRScopePlatform:
		return URLProjectADR(project, id)
	case ADRScopeService:
		return URLRepoADR(project, repo, id)
	default:
		return "", fmt.Errorf("%w: unsupported ADR scope %q", ErrInvalidURLIdentifier, scope)
	}
}

// ValidateCanonicalRelativePath validates a canonical relative browser path (optionally including safe query/fragment).
// It fails closed on empty values, open-redirect prefixes ("//"), backslashes, control/whitespace characters,
// duplicate empty path segments ("//"), or path traversal segments ("..").
func ValidateCanonicalRelativePath(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" || s != raw {
		return "", fmt.Errorf("%w: empty or untrimmed path", ErrInvalidURLIdentifier)
	}
	if !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") {
		return "", fmt.Errorf("%w: path must start with a single slash", ErrInvalidURLIdentifier)
	}
	if strings.ContainsRune(s, '\\') {
		return "", fmt.Errorf("%w: backslash not allowed in path", ErrInvalidURLIdentifier)
	}
	for _, r := range s {
		if r < 0x21 || r == 0x7f {
			return "", fmt.Errorf("%w: control or whitespace character in path", ErrInvalidURLIdentifier)
		}
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil {
		return "", fmt.Errorf("%w: path must be relative without scheme or host", ErrInvalidURLIdentifier)
	}
	pathOnly := u.Path
	if !strings.HasPrefix(pathOnly, "/") || strings.HasPrefix(pathOnly, "//") || strings.Contains(pathOnly, "//") {
		return "", fmt.Errorf("%w: malformed path segments", ErrInvalidURLIdentifier)
	}
	for seg := range strings.SplitSeq(strings.TrimPrefix(pathOnly, "/"), "/") {
		if seg == ".." || seg == "." {
			return "", fmt.Errorf("%w: path traversal segment not allowed", ErrInvalidURLIdentifier)
		}
	}
	return s, nil
}

// ValidatePublicBaseURL validates an optional http/https hub public base URL without userinfo, query, or fragment.
// An empty string is allowed and returns ("", nil).
func ValidatePublicBaseURL(baseURL string) (string, error) {
	raw := strings.TrimSpace(baseURL)
	if raw == "" {
		return "", nil
	}
	for _, r := range raw {
		if r < 0x21 || r == 0x7f {
			return "", fmt.Errorf("%w: control or whitespace character in base URL", ErrInvalidBaseURL)
		}
	}
	if strings.ContainsRune(raw, '\\') {
		return "", fmt.Errorf("%w: backslash not allowed in base URL", ErrInvalidBaseURL)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidBaseURL, err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || strings.TrimSpace(u.Host) == "" {
		return "", fmt.Errorf("%w: scheme must be http or https with non-empty host", ErrInvalidBaseURL)
	}
	if u.User != nil {
		return "", fmt.Errorf("%w: userinfo is not allowed in base URL", ErrInvalidBaseURL)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("%w: query and fragment are not allowed in base URL", ErrInvalidBaseURL)
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// JoinBaseURL safely joins an optional hub base URL with a validated canonical relative path.
// When baseURL is empty, it returns the validated relative path.
func JoinBaseURL(baseURL, canonicalPath string) (string, error) {
	cleanPath, err := ValidateCanonicalRelativePath(canonicalPath)
	if err != nil {
		return "", err
	}
	cleanBase, err := ValidatePublicBaseURL(baseURL)
	if err != nil {
		return "", err
	}
	if cleanBase == "" {
		return cleanPath, nil
	}
	return cleanBase + cleanPath, nil
}
