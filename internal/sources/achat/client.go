package achat

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config задает параметры подключения к локальному Chromium DevTools Protocol А-Чата.
type Config struct {
	Port      int
	BaseURL   string
	URLFilter string // Подстрока URL вкладки в браузере (по умолчанию achat24.ru).
	MarkRead  bool
}

func ConfigFromEnv() Config {
	port := 9333
	if raw := strings.TrimSpace(os.Getenv("ACHAT_PORT")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			port = n
		}
	}
	filter := strings.TrimSpace(os.Getenv("ACHAT_URL_FILTER"))
	if filter == "" {
		filter = "achat24.ru"
	}
	return Config{Port: port, URLFilter: filter}
}

type Client struct {
	cfg Config
}

func NewClient(cfg Config) *Client {
	if cfg.Port <= 0 {
		cfg.Port = 9333
	}
	if strings.TrimSpace(cfg.URLFilter) == "" {
		cfg.URLFilter = "achat24.ru"
	}
	return &Client{cfg: cfg}
}

type ChatInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Members int    `json:"members"`
	Unread  int    `json:"unread"`
	Last    int64  `json:"last"`
}

type Message struct {
	Timestamp int64    `json:"t"`
	From      string   `json:"from"`
	Type      string   `json:"type"`
	Body      string   `json:"body"`
	Reply     string   `json:"reply"`
	Files     []string `json:"files"`
	Decrypted string   `json:"decrypted"`
}

type ChatMessages struct {
	Chat     ChatInfo
	Messages []Message
	Gap      int64
}

type SkippedChat struct {
	Chat   string
	Unread int
}

type SyncResult struct {
	Chats   []ChatMessages
	Skipped []SkippedChat
}

const findStoreJS = `() => {
  if (window.__achatStore) return true;
  const el = document.getElementById('root') || document.body.firstElementChild;
  const k = Object.keys(el).find(k => k.startsWith('__reactContainer') || k.startsWith('_reactRootContainer'));
  let n = el[k]; n = n?.current || n?._internalRoot?.current || n;
  for (let d = 0; n && d < 80; n = n.child, d++) {
    if (n.memoizedProps?.store?.getState) { window.__achatStore = n.memoizedProps.store; return true; }
  }
  return false;
}`

const listChatsJS = `(days) => {
  const s = window.__achatStore.getState();
  const from = Date.now() - days * 864e5;
  const ts = v => +v || Date.parse(v) || 0;
  return Object.values(s.chats)
    .filter(c => !c.left && ts(c.lastEventInsertedAt) >= from && ['chat', 'group_chat', 'channel', 'thread'].includes(c.chatType))
    .sort((a, b) => ts(b.lastEventInsertedAt) - ts(a.lastEventInsertedAt))
    .map(c => ({ id: c.groupChatId, name: c.name, type: c.chatType, members: c.membersCount,
                 unread: c.unreadCounter, last: ts(c.lastEventInsertedAt) }));
}`

const readChatJS = `async (chatId, fromTs) => {
  const st = window.__achatStore;
  const ts = v => +v || Date.parse(v) || 0;
  const before = st.getState().router?.location?.pathname;
  const have = () => st.getState().messages.filter(m => m.groupChatId === chatId);
  if (!have().length) {
    st.dispatch({ type: 'OPEN_CHAT_BY_CHAT_ID', payload: { chatId } });
    for (let i = 0; i < 40 && !have().length; i++) await new Promise(r => setTimeout(r, 250));
    await new Promise(r => setTimeout(r, 500));
  }
  const s = st.getState();
  const name = h => { const p = s.profiles[h]; return p?.ctsProfile?.name || p?.phonebookProfile?.name || h?.slice(0, 8); };
  const loaded = have();
  const earliest = Math.min(...loaded.map(m => ts(m.insertedAt)));
  const out = loaded.filter(m => ts(m.insertedAt) >= fromTs && !m.deletedAt && m.eventType === 'message_new').map(m => {
    const p = m.payload || {};
    const files = (p.payload?.attachments || p.attachments || []).map(a => a?.fileName || a?.name).filter(Boolean);
    return { t: ts(m.insertedAt), from: name(m.sender), type: p.type, body: p.body || '',
             reply: p.reply ? (p.reply.body || p.reply.payload?.body || '').slice(0, 80) : '',
             files, decrypted: m.decryptionStatus };
  });
  const now = st.getState().router?.location?.pathname;
  if (before && now !== before && before.startsWith('/chats/'))
    st.dispatch({ type: 'OPEN_CHAT_BY_CHAT_ID', payload: { chatId: before.split('/')[2] } });
  return { msgs: out, gap: loaded.length >= 50 && earliest > fromTs ? earliest : 0 };
}`

func (c *Client) baseURL() string {
	if strings.TrimSpace(c.cfg.BaseURL) != "" {
		return strings.TrimRight(c.cfg.BaseURL, "/")
	}
	return fmt.Sprintf("http://127.0.0.1:%d", c.cfg.Port)
}

// Since читает расшифрованные сообщения А-Чата начиная с since.
// Чаты с unread > 0 пропускаются, если cfg.MarkRead == false.
func (c *Client) Since(ctx context.Context, since time.Time) (SyncResult, error) {
	wsURL, err := c.discoverPageWS(ctx)
	if err != nil {
		return SyncResult{}, err
	}
	cdp, err := dialCDP(ctx, wsURL)
	if err != nil {
		return SyncResult{}, err
	}
	defer cdp.Close()

	var storeFound bool
	if err := cdp.eval(findStoreJS, nil, &storeFound); err != nil {
		return SyncResult{}, fmt.Errorf("achat find store: %w", err)
	}
	if !storeFound {
		return SyncResult{}, errors.New("не удалось найти Redux store в открытом окне А-Чата")
	}

	days := int(time.Since(since).Hours()/24) + 2
	if days < 1 {
		days = 1
	}
	var chats []ChatInfo
	if err := cdp.eval(listChatsJS, []any{days}, &chats); err != nil {
		return SyncResult{}, fmt.Errorf("achat list chats: %w", err)
	}

	fromMs := since.UnixMilli()
	var res SyncResult
	for _, ch := range chats {
		if ch.Last > 0 && ch.Last < fromMs {
			continue
		}
		if ch.Unread > 0 && !c.cfg.MarkRead {
			res.Skipped = append(res.Skipped, SkippedChat{Chat: ch.Name, Unread: ch.Unread})
			continue
		}
		var pageOut struct {
			Msgs []Message `json:"msgs"`
			Gap  int64     `json:"gap"`
		}
		if err := cdp.eval(readChatJS, []any{ch.ID, fromMs}, &pageOut); err != nil {
			continue
		}
		if len(pageOut.Msgs) > 0 {
			res.Chats = append(res.Chats, ChatMessages{
				Chat:     ch,
				Messages: pageOut.Msgs,
				Gap:      pageOut.Gap,
			})
		}
	}
	return res, nil
}

func (c *Client) discoverPageWS(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+"/json/list", nil)
	if err != nil {
		return "", err
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("А-Чат не отвечает на порту %d (запустите: open -a \"А-Чат\" --args --remote-debugging-port=%d): %w", c.cfg.Port, c.cfg.Port, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("А-Чат CDP /json/list вернул HTTP %d", resp.StatusCode)
	}
	var targets []struct {
		Type                 string `json:"type"`
		URL                  string `json:"url"`
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&targets); err != nil {
		return "", fmt.Errorf("decode CDP targets: %w", err)
	}
	filter := strings.ToLower(strings.TrimSpace(c.cfg.URLFilter))
	fallback := ""
	for _, t := range targets {
		if t.Type != "page" || strings.TrimSpace(t.WebSocketDebuggerURL) == "" {
			continue
		}
		if filter != "" && strings.Contains(strings.ToLower(t.URL), filter) {
			return t.WebSocketDebuggerURL, nil
		}
		if fallback == "" {
			fallback = t.WebSocketDebuggerURL
		}
	}
	if fallback != "" {
		return fallback, nil
	}
	return "", errors.New("страница А-Чата не найдена в CDP /json/list")
}

type cdpConn struct {
	conn net.Conn
	br   *bufio.Reader
	seq  int
}

func dialCDP(ctx context.Context, wsURL string) (*cdpConn, error) {
	u, err := url.Parse(wsURL)
	if err != nil {
		return nil, err
	}
	host := u.Host
	if !strings.Contains(host, ":") {
		host += ":80"
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", host)
	if err != nil {
		return nil, err
	}
	var keyBytes [16]byte
	_, _ = rand.Read(keyBytes[:])
	wsKey := base64.StdEncoding.EncodeToString(keyBytes[:])
	path := u.RequestURI()
	if path == "" {
		path = "/"
	}
	req := fmt.Sprintf("GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n", path, u.Host, wsKey)
	if _, err := conn.Write([]byte(req)); err != nil {
		_ = conn.Close()
		return nil, err
	}
	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil || !strings.Contains(statusLine, "101") {
		_ = conn.Close()
		return nil, fmt.Errorf("websocket handshake failed: %q %v", strings.TrimSpace(statusLine), err)
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			_ = conn.Close()
			return nil, err
		}
		if line == "\r\n" || line == "\n" {
			break
		}
	}
	return &cdpConn{conn: conn, br: br}, nil
}

func (c *cdpConn) Close() error {
	if c.conn != nil {
		return c.conn.Close()
	}
	return nil
}

func (c *cdpConn) writeTextFrame(payload []byte) error {
	var header []byte
	header = append(header, 0x81)
	n := len(payload)
	switch {
	case n < 126:
		header = append(header, byte(0x80|n))
	case n < 65536:
		header = append(header, 0x80|126)
		var b [2]byte
		binary.BigEndian.PutUint16(b[:], uint16(n))
		header = append(header, b[:]...)
	default:
		header = append(header, 0x80|127)
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(n))
		header = append(header, b[:]...)
	}
	var mask [4]byte
	_, _ = rand.Read(mask[:])
	header = append(header, mask[:]...)
	masked := make([]byte, n)
	for i := 0; i < n; i++ {
		masked[i] = payload[i] ^ mask[i%4]
	}
	if _, err := c.conn.Write(header); err != nil {
		return err
	}
	_, err := c.conn.Write(masked)
	return err
}

func (c *cdpConn) readTextFrame() ([]byte, error) {
	for {
		var hdr [2]byte
		if _, err := io.ReadFull(c.br, hdr[:]); err != nil {
			return nil, err
		}
		opcode := hdr[0] & 0x0F
		masked := hdr[1]&0x80 != 0
		length := uint64(hdr[1] & 0x7F)
		switch length {
		case 126:
			var b [2]byte
			if _, err := io.ReadFull(c.br, b[:]); err != nil {
				return nil, err
			}
			length = uint64(binary.BigEndian.Uint16(b[:]))
		case 127:
			var b [8]byte
			if _, err := io.ReadFull(c.br, b[:]); err != nil {
				return nil, err
			}
			length = binary.BigEndian.Uint64(b[:])
		}
		var mask [4]byte
		if masked {
			if _, err := io.ReadFull(c.br, mask[:]); err != nil {
				return nil, err
			}
		}
		data := make([]byte, length)
		if _, err := io.ReadFull(c.br, data); err != nil {
			return nil, err
		}
		if masked {
			for i := range data {
				data[i] ^= mask[i%4]
			}
		}
		if opcode == 0x8 {
			return nil, io.EOF
		}
		if opcode == 0x9 {
			continue
		}
		if opcode == 0x1 || opcode == 0x0 {
			return data, nil
		}
	}
}

func (c *cdpConn) eval(fnExpr string, args []any, out any) error {
	c.seq++
	id := c.seq
	if args == nil {
		args = []any{}
	}
	argsJSON, err := json.Marshal(args)
	if err != nil {
		return err
	}
	req := map[string]any{
		"id":     id,
		"method": "Runtime.evaluate",
		"params": map[string]any{
			"expression":    fmt.Sprintf("(%s)(...%s)", fnExpr, string(argsJSON)),
			"awaitPromise":  true,
			"returnByValue": true,
		},
	}
	rawReq, err := json.Marshal(req)
	if err != nil {
		return err
	}
	_ = c.conn.SetDeadline(time.Now().Add(15 * time.Second))
	if err := c.writeTextFrame(rawReq); err != nil {
		return err
	}
	for {
		rawResp, err := c.readTextFrame()
		if err != nil {
			return err
		}
		var msg struct {
			ID     int `json:"id"`
			Result struct {
				Result struct {
					Value json.RawMessage `json:"value"`
				} `json:"result"`
				ExceptionDetails json.RawMessage `json:"exceptionDetails"`
			} `json:"result"`
			Error json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal(rawResp, &msg); err != nil || msg.ID != id {
			continue
		}
		if len(msg.Error) > 0 && string(msg.Error) != "null" {
			return fmt.Errorf("CDP error: %s", string(msg.Error))
		}
		if len(msg.Result.ExceptionDetails) > 0 && string(msg.Result.ExceptionDetails) != "null" {
			return fmt.Errorf("CDP exception: %s", string(msg.Result.ExceptionDetails))
		}
		if out != nil && len(msg.Result.Result.Value) > 0 {
			return json.Unmarshal(msg.Result.Result.Value, out)
		}
		return nil
	}
}
