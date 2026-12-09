package achat

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAChatClientSinceSkipsUnreadByDefault(t *testing.T) {
	nowMs := time.Now().UTC().UnixMilli()
	var openedChatIDs []string

	var ts *httptest.Server
	ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/json/list" {
			wsURL := "ws://" + r.Host + "/devtools/page/1"
			_ = json.NewEncoder(w).Encode([]map[string]string{
				{"type": "page", "webSocketDebuggerUrl": wsURL},
			})
			return
		}
		if r.URL.Path == "/devtools/page/1" {
			key := r.Header.Get("Sec-WebSocket-Key")
			h := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
			accept := base64.StdEncoding.EncodeToString(h[:])
			hj, ok := w.(http.Hijacker)
			if !ok {
				return
			}
			conn, rw, err := hj.Hijack()
			if err != nil {
				return
			}
			defer conn.Close()
			_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + accept + "\r\n\r\n")
			_ = rw.Flush()
			br := bufio.NewReader(conn)
			for {
				frame, err := readServerWSFrame(br)
				if err != nil {
					return
				}
				var req struct {
					ID     int `json:"id"`
					Params struct {
						Expression string `json:"expression"`
					} `json:"params"`
				}
				if err := json.Unmarshal(frame, &req); err != nil {
					return
				}
				var val any
				switch {
				case strings.Contains(req.Params.Expression, "__achatStore) return true"):
					val = true
				case strings.Contains(req.Params.Expression, "lastEventInsertedAt"):
					val = []ChatInfo{
						{ID: "chat-read", Name: "Команда RINT", Type: "group_chat", Unread: 0, Last: nowMs},
						{ID: "chat-unread", Name: "Личный чат", Type: "chat", Unread: 3, Last: nowMs},
					}
				default:
					if strings.Contains(req.Params.Expression, "chat-unread") {
						openedChatIDs = append(openedChatIDs, "chat-unread")
					}
					if strings.Contains(req.Params.Expression, "chat-read") {
						openedChatIDs = append(openedChatIDs, "chat-read")
					}
					val = map[string]any{
						"msgs": []Message{{Timestamp: nowMs, From: "Саша", Type: "text", Body: "Привет из А-Чата"}},
						"gap":  0,
					}
				}
				respBytes, _ := json.Marshal(map[string]any{
					"id":     req.ID,
					"result": map[string]any{"result": map[string]any{"value": val}},
				})
				_ = writeServerWSFrame(conn, respBytes)
			}
		}
	}))
	defer ts.Close()

	client := NewClient(Config{BaseURL: ts.URL, MarkRead: false})
	res, err := client.Since(context.Background(), time.Now().UTC().Add(-time.Hour))
	if err != nil {
		t.Fatalf("Since failed: %v", err)
	}
	if len(res.Chats) != 1 || res.Chats[0].Chat.Name != "Команда RINT" || len(res.Chats[0].Messages) != 1 {
		t.Fatalf("unexpected chats: %+v", res.Chats)
	}
	if len(res.Skipped) != 1 || res.Skipped[0].Chat != "Личный чат" || res.Skipped[0].Unread != 3 {
		t.Fatalf("expected skipped unread chat, got %+v", res.Skipped)
	}
	for _, cid := range openedChatIDs {
		if cid == "chat-unread" {
			t.Fatalf("unread chat must not be opened when MarkRead=false")
		}
	}
}

func readServerWSFrame(br *bufio.Reader) ([]byte, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(br, hdr[:]); err != nil {
		return nil, err
	}
	masked := hdr[1]&0x80 != 0
	length := uint64(hdr[1] & 0x7F)
	switch length {
	case 126:
		var b [2]byte
		if _, err := io.ReadFull(br, b[:]); err != nil {
			return nil, err
		}
		length = uint64(binary.BigEndian.Uint16(b[:]))
	case 127:
		var b [8]byte
		if _, err := io.ReadFull(br, b[:]); err != nil {
			return nil, err
		}
		length = binary.BigEndian.Uint64(b[:])
	}
	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(br, mask[:]); err != nil {
			return nil, err
		}
	}
	data := make([]byte, length)
	if _, err := io.ReadFull(br, data); err != nil {
		return nil, err
	}
	if masked {
		for i := range data {
			data[i] ^= mask[i%4]
		}
	}
	return data, nil
}

func writeServerWSFrame(w io.Writer, payload []byte) error {
	var hdr []byte
	hdr = append(hdr, 0x81)
	n := len(payload)
	if n < 126 {
		hdr = append(hdr, byte(n))
	} else {
		hdr = append(hdr, 126)
		var b [2]byte
		binary.BigEndian.PutUint16(b[:], uint16(n))
		hdr = append(hdr, b[:]...)
	}
	if _, err := w.Write(hdr); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}

func TestAChatDiscoverPrefersAchat24Tab(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]string{
			{"type": "page", "url": "https://example.com/", "webSocketDebuggerUrl": "ws://127.0.0.1:9333/devtools/page/other"},
			{"type": "page", "url": "https://achat24.ru/#/chats/1", "webSocketDebuggerUrl": "ws://127.0.0.1:9333/devtools/page/achat"},
		})
	}))
	defer ts.Close()

	client := NewClient(Config{BaseURL: ts.URL})
	ws, err := client.discoverPageWS(context.Background())
	if err != nil {
		t.Fatalf("discoverPageWS: %v", err)
	}
	if ws != "ws://127.0.0.1:9333/devtools/page/achat" {
		t.Fatalf("expected achat24.ru tab ws, got %q", ws)
	}
}
