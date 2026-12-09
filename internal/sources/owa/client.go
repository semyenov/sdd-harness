package owa

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const defaultUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36"

// ExecRunner абстрагирует запуск нативных бинарников (curl, security) для детерминированных тестов.
type ExecRunner interface {
	Run(ctx context.Context, name string, args []string, stdin string, env []string) (stdout string, stderr string, err error)
}

type osExecRunner struct{}

func (osExecRunner) Run(ctx context.Context, name string, args []string, stdin string, env []string) (string, string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	if len(env) > 0 {
		cmd.Env = env
	}
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	return outBuf.String(), errBuf.String(), err
}

// Config описывает параметры read-only подключения к Exchange 2019 OWA.
type Config struct {
	Host            string
	IP              string
	Login           string
	KeychainService string
	CookiesPath     string
	Password        string
	Runner          ExecRunner
}

// ConfigFromEnv загружает настройки OWA из переменных окружения.
func ConfigFromEnv() Config {
	host := strings.TrimSpace(os.Getenv("OWA_HOST"))
	if host == "" {
		host = "owa.alfabank.ru"
	}
	svc := strings.TrimSpace(os.Getenv("OWA_KEYCHAIN_SERVICE"))
	if svc == "" {
		svc = "rint-exchange"
	}
	cookies := strings.TrimSpace(os.Getenv("OWA_COOKIES_PATH"))
	if cookies == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			cookies = filepath.Join(home, ".config", "sdd-harness", "owa-cookies.txt")
		}
	}
	return Config{
		Host:            host,
		IP:              strings.TrimSpace(os.Getenv("OWA_IP")),
		Login:           strings.TrimSpace(os.Getenv("OWA_LOGIN")),
		KeychainService: svc,
		CookiesPath:     cookies,
		Password:        os.Getenv("OWA_PASSWORD"),
	}
}

// Client — read-only клиент Exchange OWA (FindItem, GetItem).
type Client struct {
	cfg Config
}

func NewClient(cfg Config) *Client {
	if cfg.Host == "" {
		cfg.Host = "owa.alfabank.ru"
	}
	if cfg.KeychainService == "" {
		cfg.KeychainService = "rint-exchange"
	}
	if cfg.Runner == nil {
		cfg.Runner = osExecRunner{}
	}
	return &Client{cfg: cfg}
}

type MessageSummary struct {
	ID             string
	Subject        string
	FromName       string
	FromEmail      string
	ReceivedAt     time.Time
	Folder         string
	Preview        string
	HasAttachments bool
}

type MessageDetail struct {
	MessageSummary
	Body        string
	Attachments []string
}

func (c *Client) resolvePassword(ctx context.Context) (string, error) {
	if strings.TrimSpace(c.cfg.Login) == "" {
		return "", errors.New("OWA_LOGIN не задан (например: export OWA_LOGIN='moscow\\U_...')")
	}
	if c.cfg.Password != "" {
		return c.cfg.Password, nil
	}
	stdout, _, err := c.cfg.Runner.Run(ctx, "security", []string{
		"find-generic-password", "-a", c.cfg.Login, "-s", c.cfg.KeychainService, "-w",
	}, "", nil)
	if err != nil || strings.TrimSpace(stdout) == "" {
		return "", fmt.Errorf("пароль не найден в Keychain (service=%s, account=%s): добавьте через security add-generic-password", c.cfg.KeychainService, c.cfg.Login)
	}
	return strings.TrimRight(stdout, "\r\n"), nil
}

func (c *Client) curlRequest(ctx context.Context, path string, data string, headers []string, retry bool) (int, string, error) {
	secret, err := c.resolvePassword(ctx)
	if err != nil {
		return 0, "", err
	}
	if c.cfg.CookiesPath != "" {
		_ = os.MkdirAll(filepath.Dir(c.cfg.CookiesPath), 0o700)
		if _, statErr := os.Stat(c.cfg.CookiesPath); os.IsNotExist(statErr) {
			if f, fErr := os.OpenFile(c.cfg.CookiesPath, os.O_CREATE|os.O_WRONLY, 0o600); fErr == nil {
				_ = f.Close()
			}
		}
	}

	args := []string{
		"-s", "--noproxy", "*", "--ntlm", "-K", "-",
		"--connect-timeout", "5", "--max-time", "60",
		"-A", defaultUserAgent,
	}
	if c.cfg.IP != "" {
		args = append(args, "--resolve", fmt.Sprintf("%s:443:%s", c.cfg.Host, c.cfg.IP))
	}
	if c.cfg.CookiesPath != "" {
		args = append(args, "-c", c.cfg.CookiesPath, "-b", c.cfg.CookiesPath)
	}
	args = append(args, "-w", "\n%{http_code}", "https://"+c.cfg.Host+path)
	for _, h := range headers {
		args = append(args, "-H", h)
	}
	if data != "" {
		args = append(args, "--data-binary", data)
	}

	escapedLogin := strings.ReplaceAll(c.cfg.Login, `\`, `\\`)
	escapedSecret := strings.ReplaceAll(strings.ReplaceAll(secret, `\`, `\\`), `"`, `\"`)
	stdinCfg := fmt.Sprintf("user = \"%s:%s\"\n", escapedLogin, escapedSecret)

	var env []string
	for _, kv := range os.Environ() {
		if idx := strings.IndexByte(kv, '='); idx > 0 {
			if strings.Contains(strings.ToLower(kv[:idx]), "proxy") {
				continue
			}
		}
		env = append(env, kv)
	}

	stdout, _, err := c.cfg.Runner.Run(ctx, "curl", args, stdinCfg, env)
	if err != nil && strings.TrimSpace(stdout) == "" {
		return 0, "", fmt.Errorf("curl OWA %s: %w", path, err)
	}
	idx := strings.LastIndex(stdout, "\n")
	body := stdout
	codeStr := ""
	if idx >= 0 {
		body = stdout[:idx]
		codeStr = strings.TrimSpace(stdout[idx+1:])
	}
	code := 0
	_, _ = fmt.Sscanf(codeStr, "%d", &code)
	if code == 401 && retry {
		return c.curlRequest(ctx, path, data, headers, false)
	}
	return code, body, nil
}

func (c *Client) readCanary() string {
	if c.cfg.CookiesPath == "" {
		return ""
	}
	raw, err := os.ReadFile(c.cfg.CookiesPath)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) == 7 && fields[5] == "X-OWA-CANARY" {
			return strings.TrimSpace(fields[6])
		}
	}
	return ""
}

func (c *Client) ensureSession(ctx context.Context) (string, error) {
	if can := c.readCanary(); can != "" {
		return can, nil
	}
	code, _, err := c.curlRequest(ctx, "/owa/", "", nil, true)
	if err != nil {
		return "", err
	}
	if code == 302 {
		_, _, _ = c.curlRequest(ctx, "/owa/languageselection.aspx", "", nil, true)
		form := "destination=&localeName=ru-RU&tzid=Russian%20Standard%20Time&saveLanguageAndTimezone=1&X-OWA-CANARY=" + c.readCanary()
		_, _, _ = c.curlRequest(ctx, "/owa/lang.owa", form, nil, true)
		code, _, err = c.curlRequest(ctx, "/owa/", "", nil, true)
		if err != nil {
			return "", err
		}
	}
	can := c.readCanary()
	if code != 200 || can == "" {
		return "", fmt.Errorf("owa login failed: HTTP %d (no X-OWA-CANARY)", code)
	}
	return can, nil
}

type owaTimeZoneDef struct {
	Type string `json:"__type"`
	ID   string `json:"Id"`
}

type owaTimeZoneContext struct {
	Type               string         `json:"__type"`
	TimeZoneDefinition owaTimeZoneDef `json:"TimeZoneDefinition"`
}

type owaHeader struct {
	Type                 string             `json:"__type"`
	RequestServerVersion string             `json:"RequestServerVersion"`
	TimeZoneContext      owaTimeZoneContext `json:"TimeZoneContext"`
}

type owaEnvelope struct {
	Type   string    `json:"__type"`
	Header owaHeader `json:"Header"`
	Body   any       `json:"Body"`
}

type owaPropURI struct {
	Type     string `json:"__type"`
	FieldURI string `json:"FieldURI"`
}

type owaItemShape struct {
	Type                 string       `json:"__type"`
	BaseShape            string       `json:"BaseShape"`
	BodyType             string       `json:"BodyType,omitempty"`
	AdditionalProperties []owaPropURI `json:"AdditionalProperties,omitempty"`
}

type owaDistinguishedFolderID struct {
	Type string `json:"__type"`
	ID   string `json:"Id"`
}

type owaItemID struct {
	Type string `json:"__type"`
	ID   string `json:"Id"`
}

type owaPageView struct {
	Type               string `json:"__type"`
	BasePoint          string `json:"BasePoint"`
	Offset             int    `json:"Offset"`
	MaxEntriesReturned int    `json:"MaxEntriesReturned"`
}

type owaSortResult struct {
	Type  string     `json:"__type"`
	Order string     `json:"Order"`
	Path  owaPropURI `json:"Path"`
}

type owaFindItemBody struct {
	Type            string                     `json:"__type"`
	ItemShape       owaItemShape               `json:"ItemShape"`
	ParentFolderIds []owaDistinguishedFolderID `json:"ParentFolderIds"`
	Traversal       string                     `json:"Traversal"`
	Paging          owaPageView                `json:"Paging"`
	SortOrder       []owaSortResult            `json:"SortOrder"`
}

type owaGetItemBody struct {
	Type      string       `json:"__type"`
	ItemShape owaItemShape `json:"ItemShape"`
	ItemIds   []owaItemID  `json:"ItemIds"`
}

func (c *Client) callService(ctx context.Context, action string, body any) (json.RawMessage, error) {
	return c.callServiceRetry(ctx, action, body, true)
}

func (c *Client) callServiceRetry(ctx context.Context, action string, body any, retry bool) (json.RawMessage, error) {
	canary, err := c.ensureSession(ctx)
	if err != nil {
		return nil, err
	}
	envelope := owaEnvelope{
		Type: action + "JsonRequest:#Exchange",
		Header: owaHeader{
			Type:                 "JsonRequestHeaders:#Exchange",
			RequestServerVersion: "Exchange2016",
			TimeZoneContext: owaTimeZoneContext{
				Type: "TimeZoneContext:#Exchange",
				TimeZoneDefinition: owaTimeZoneDef{
					Type: "TimeZoneDefinitionType:#Exchange",
					ID:   "Russian Standard Time",
				},
			},
		},
		Body: body,
	}
	payload, err := json.Marshal(envelope)
	if err != nil {
		return nil, err
	}
	headers := []string{
		"Action: " + action,
		"X-OWA-CANARY: " + canary,
		"Content-Type: application/json; charset=UTF-8",
		"X-Requested-With: XMLHttpRequest",
	}
	code, text, err := c.curlRequest(ctx, "/owa/service.svc?action="+action, string(payload), headers, true)
	if err != nil {
		return nil, err
	}
	if code != 200 {
		if retry && (code == 302 || code == 401 || code == 440 || code == 449) {
			if c.cfg.CookiesPath != "" {
				_ = os.Remove(c.cfg.CookiesPath)
			}
			return c.callServiceRetry(ctx, action, body, false)
		}
		return nil, fmt.Errorf("owa service %s HTTP %d", action, code)
	}
	var resp struct {
		Body struct {
			ResponseMessages struct {
				Items []json.RawMessage `json:"Items"`
			} `json:"ResponseMessages"`
		} `json:"Body"`
	}
	if err := json.Unmarshal([]byte(text), &resp); err != nil {
		return nil, fmt.Errorf("decode owa %s response: %w", action, err)
	}
	if len(resp.Body.ResponseMessages.Items) == 0 {
		return nil, fmt.Errorf("owa %s returned empty ResponseMessages", action)
	}
	return resp.Body.ResponseMessages.Items[0], nil
}

func propURI(name string) owaPropURI {
	return owaPropURI{
		Type:     "PropertyUri:#Exchange",
		FieldURI: name,
	}
}

// Recent возвращает последние письма из указанной папки (inbox, sentitems и др.) начиная с since.
func (c *Client) Recent(ctx context.Context, folder string, limit int, since time.Time) ([]MessageSummary, error) {
	if folder == "" {
		folder = "inbox"
	}
	if limit <= 0 {
		limit = 50
	}
	body := owaFindItemBody{
		Type: "FindItemRequest:#Exchange",
		ItemShape: owaItemShape{
			Type:      "ItemResponseShape:#Exchange",
			BaseShape: "IdOnly",
			AdditionalProperties: []owaPropURI{
				propURI("Subject"),
				propURI("DateTimeReceived"),
				propURI("From"),
				propURI("HasAttachments"),
				propURI("Preview"),
			},
		},
		ParentFolderIds: []owaDistinguishedFolderID{
			{Type: "DistinguishedFolderId:#Exchange", ID: folder},
		},
		Traversal: "Shallow",
		Paging: owaPageView{
			Type:               "IndexedPageView:#Exchange",
			BasePoint:          "Beginning",
			Offset:             0,
			MaxEntriesReturned: limit,
		},
		SortOrder: []owaSortResult{
			{
				Type:  "SortResults:#Exchange",
				Order: "Descending",
				Path:  propURI("DateTimeReceived"),
			},
		},
	}
	raw, err := c.callService(ctx, "FindItem", body)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		RootFolder struct {
			Items []struct {
				ItemId struct {
					Id string `json:"Id"`
				} `json:"ItemId"`
				Subject          string `json:"Subject"`
				DateTimeReceived string `json:"DateTimeReceived"`
				Preview          string `json:"Preview"`
				HasAttachments   bool   `json:"HasAttachments"`
				From             struct {
					Mailbox struct {
						Name         string `json:"Name"`
						EmailAddress string `json:"EmailAddress"`
					} `json:"Mailbox"`
				} `json:"From"`
			} `json:"Items"`
		} `json:"RootFolder"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("decode FindItem: %w", err)
	}
	out := make([]MessageSummary, 0, len(parsed.RootFolder.Items))
	for _, it := range parsed.RootFolder.Items {
		dt := parseOWATime(it.DateTimeReceived)
		if !since.IsZero() && !dt.IsZero() && dt.Before(since) {
			continue
		}
		out = append(out, MessageSummary{
			ID:             it.ItemId.Id,
			Subject:        it.Subject,
			FromName:       it.From.Mailbox.Name,
			FromEmail:      it.From.Mailbox.EmailAddress,
			ReceivedAt:     dt,
			Folder:         folder,
			Preview:        it.Preview,
			HasAttachments: it.HasAttachments,
		})
	}
	return out, nil
}

// Show загружает полный текст письма и список имен вложений по ItemId.
func (c *Client) Show(ctx context.Context, itemID string) (MessageDetail, error) {
	body := owaGetItemBody{
		Type: "GetItemRequest:#Exchange",
		ItemShape: owaItemShape{
			Type:      "ItemResponseShape:#Exchange",
			BaseShape: "Default",
			BodyType:  "Text",
			AdditionalProperties: []owaPropURI{
				propURI("DateTimeReceived"),
				propURI("Attachments"),
				propURI("Body"),
			},
		},
		ItemIds: []owaItemID{
			{Type: "ItemId:#Exchange", ID: itemID},
		},
	}
	raw, err := c.callService(ctx, "GetItem", body)
	if err != nil {
		return MessageDetail{}, err
	}
	var parsed struct {
		Items []struct {
			ItemId struct {
				Id string `json:"Id"`
			} `json:"ItemId"`
			Subject          string `json:"Subject"`
			DateTimeReceived string `json:"DateTimeReceived"`
			From             struct {
				Mailbox struct {
					Name         string `json:"Name"`
					EmailAddress string `json:"EmailAddress"`
				} `json:"Mailbox"`
			} `json:"From"`
			Body struct {
				Value string `json:"Value"`
			} `json:"Body"`
			Attachments []struct {
				Name     string `json:"Name"`
				IsInline bool   `json:"IsInline"`
			} `json:"Attachments"`
		} `json:"Items"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return MessageDetail{}, fmt.Errorf("decode GetItem: %w", err)
	}
	if len(parsed.Items) == 0 {
		return MessageDetail{}, errors.New("owa GetItem returned no items")
	}
	it := parsed.Items[0]
	var atts []string
	for _, a := range it.Attachments {
		if !a.IsInline && strings.TrimSpace(a.Name) != "" {
			atts = append(atts, a.Name)
		}
	}
	return MessageDetail{
		MessageSummary: MessageSummary{
			ID:             it.ItemId.Id,
			Subject:        it.Subject,
			FromName:       it.From.Mailbox.Name,
			FromEmail:      it.From.Mailbox.EmailAddress,
			ReceivedAt:     parseOWATime(it.DateTimeReceived),
			HasAttachments: len(atts) > 0,
		},
		Body:        it.Body.Value,
		Attachments: atts,
	}, nil
}

func parseOWATime(raw string) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}
