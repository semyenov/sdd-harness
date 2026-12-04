package contracts

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	AuditV1Version        = "audit.v1"
	AuditV1MaxDurationMS  = int64(9007199254740991) // 2^53 - 1
)

var (
	uuidV4Re    = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	hex64Re     = regexp.MustCompile(`^[0-9a-f]{64}$`)
	rfc3339ZRe  = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z$`)
)

// AuditV1WireEvent представляет одно событие внутри пакетного запроса audit.v1.
type AuditV1WireEvent struct {
	EventID     string         `json:"event_id"`
	PayloadHash string         `json:"payload_hash"`
	Payload     map[string]any `json:"payload"`
}

// AuditV1ParsedEvent хранит строго провалидированное событие audit.v1 вместе с его каноническими байтами.
type AuditV1ParsedEvent struct {
	EventID        string
	PayloadHash    string
	CanonicalBytes []byte
	Event          AuditEvent
}

// AuditV1BatchRequest представляет строго провалидированный пакетный запрос audit.v1.
type AuditV1BatchRequest struct {
	Version    string
	ProducerID string
	BatchID    string
	Events     []AuditV1ParsedEvent
}

// AuditV1AckEvent представляет одно подтвержденное событие в ответе audit.v1.
type AuditV1AckEvent struct {
	EventID     string `json:"event_id"`
	PayloadHash string `json:"payload_hash"`
}

// AuditV1AckResponse -- это подтвержденный HTTP 200 ответ на POST /api/v1/audit/batch.
type AuditV1AckResponse struct {
	Version    string            `json:"version"`
	ProducerID string            `json:"producer_id"`
	BatchID    string            `json:"batch_id"`
	Events     []AuditV1AckEvent `json:"events"`
}

// IsLowerUUIDv4 проверяет, что s является строкой UUIDv4 в нижнем регистре с дефисами.
func IsLowerUUIDv4(s string) bool {
	return uuidV4Re.MatchString(s)
}

// IsLowerHex64 проверяет, что s является 64-символьным шестнадцатеричным дайджестом в нижнем регистре.
func IsLowerHex64(s string) bool {
	return hex64Re.MatchString(s)
}

// FormatAuditV1Timestamp форматирует t в UTC RFC 3339 с суффиксом Z и без хвостовых нулей в дробной части.
func FormatAuditV1Timestamp(t time.Time) string {
	u := t.UTC()
	if u.Nanosecond() == 0 {
		return u.Format("2006-01-02T15:04:05Z")
	}
	frac := fmt.Sprintf("%09d", u.Nanosecond())
	frac = strings.TrimRight(frac, "0")
	return u.Format("2006-01-02T15:04:05") + "." + frac + "Z"
}

func validateAuditV1Timestamp(s string) (time.Time, error) {
	if !rfc3339ZRe.MatchString(s) {
		return time.Time{}, errors.New("occurred_at must be UTC RFC 3339 with Z")
	}
	if dot := strings.IndexByte(s, '.'); dot >= 0 {
		frac := s[dot+1 : len(s)-1]
		if strings.HasSuffix(frac, "0") {
			return time.Time{}, errors.New("occurred_at fractional seconds must not have trailing zeroes")
		}
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, err
	}
	return t.UTC(), nil
}

// CanonicalAuditPayloadMap преобразует AuditEvent в провалидированное отображение map,
// опуская пустые необязательные поля.
func CanonicalAuditPayloadMap(ev AuditEvent) (map[string]any, error) {
	if ev.OccurredAt.IsZero() {
		return nil, errors.New("occurred_at is required")
	}
	m := map[string]any{
		"occurred_at": FormatAuditV1Timestamp(ev.OccurredAt),
		"actor_id":    ev.ActorID,
		"agent_kind":  ev.AgentKind,
		"session_id":  ev.SessionID,
		"phase":       string(ev.Phase),
		"hook_event":  ev.HookEvent,
		"decision":    ev.Decision,
		"duration_ms": ev.DurationMS,
	}
	if ev.ToolName != "" {
		m["tool_name"] = ev.ToolName
	}
	if ev.Reason != "" {
		m["reason"] = ev.Reason
	}
	if ev.FilePath != "" {
		m["file_path"] = ev.FilePath
	}
	if ev.FileSHA256 != "" {
		m["file_sha256"] = ev.FileSHA256
	}
	if ev.CommandSHA256 != "" {
		m["command_sha256"] = ev.CommandSHA256
	}
	if _, _, err := validateAndCanonicalizePayload(m); err != nil {
		return nil, err
	}
	return m, nil
}

// CanonicalAuditPayloadBytes возвращает канонические UTF-8 байты по RFC 8785 JCS и SHA-256 hex в нижнем регистре.
func CanonicalAuditPayloadBytes(ev AuditEvent) ([]byte, string, error) {
	m, err := CanonicalAuditPayloadMap(ev)
	if err != nil {
		return nil, "", err
	}
	_, raw, err := validateAndCanonicalizePayload(m)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:]), nil
}

// ParseAndValidateAuditV1Request строго разбирает сырые байты JSON с проверкой дублирующихся ключей,
// точных наборов полей, корректности UTF-8/Unicode, хеширования RFC 8785 JCS и инвариантов audit.v1.
func ParseAndValidateAuditV1Request(raw []byte) (*AuditV1BatchRequest, error) {
	if !utf8.Valid(raw) {
		return nil, errors.New("request body is not valid UTF-8")
	}
	if bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) {
		return nil, errors.New("UTF-8 BOM is not allowed")
	}
	rootVal, err := parseStrictJSON(raw)
	if err != nil {
		return nil, err
	}
	env, ok := rootVal.(map[string]any)
	if !ok {
		return nil, errors.New("request body must be a JSON object")
	}
	if err := requireExactKeys(env, []string{"version", "producer_id", "batch_id", "events"}); err != nil {
		return nil, fmt.Errorf("envelope: %w", err)
	}
	version, ok := env["version"].(string)
	if !ok || version != AuditV1Version {
		return nil, errors.New("unsupported version; expected audit.v1")
	}
	producerID, ok := env["producer_id"].(string)
	if !ok || !IsLowerUUIDv4(producerID) {
		return nil, errors.New("invalid producer_id (must be lowercase UUIDv4)")
	}
	batchID, ok := env["batch_id"].(string)
	if !ok || !IsLowerUUIDv4(batchID) {
		return nil, errors.New("invalid batch_id (must be lowercase UUIDv4)")
	}
	eventsAny, ok := env["events"].([]any)
	if !ok || len(eventsAny) == 0 {
		return nil, errors.New("events must be a non-empty array")
	}

	seenIDs := make(map[string]bool, len(eventsAny))
	parsed := make([]AuditV1ParsedEvent, 0, len(eventsAny))
	for i, itemAny := range eventsAny {
		item, ok := itemAny.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("events[%d] must be a JSON object", i)
		}
		if err := requireExactKeys(item, []string{"event_id", "payload_hash", "payload"}); err != nil {
			return nil, fmt.Errorf("events[%d]: %w", i, err)
		}
		eventID, ok := item["event_id"].(string)
		if !ok || !IsLowerUUIDv4(eventID) {
			return nil, fmt.Errorf("events[%d]: invalid event_id", i)
		}
		if seenIDs[eventID] {
			return nil, fmt.Errorf("events[%d]: duplicate event_id %s in batch", i, eventID)
		}
		seenIDs[eventID] = true

		payloadHash, ok := item["payload_hash"].(string)
		if !ok || !IsLowerHex64(payloadHash) {
			return nil, fmt.Errorf("events[%d]: invalid payload_hash", i)
		}
		payloadObj, ok := item["payload"].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("events[%d]: payload must be a JSON object", i)
		}
		ev, canon, err := validateAndCanonicalizePayload(payloadObj)
		if err != nil {
			return nil, fmt.Errorf("events[%d]: %w", i, err)
		}
		sum := sha256.Sum256(canon)
		recomputed := hex.EncodeToString(sum[:])
		if recomputed != payloadHash {
			return nil, fmt.Errorf("events[%d]: payload_hash mismatch", i)
		}
		parsed = append(parsed, AuditV1ParsedEvent{
			EventID:        eventID,
			PayloadHash:    recomputed,
			CanonicalBytes: canon,
			Event:          ev,
		})
	}

	return &AuditV1BatchRequest{
		Version:    version,
		ProducerID: producerID,
		BatchID:    batchID,
		Events:     parsed,
	}, nil
}

// ValidateAuditV1Ack строго проверяет подтверждение сервера относительно отправленного пакета.
// Обобщенные 2xx-ответы, отсутствующие/лишние/дублирующиеся события, неверный producer/batch или несовпадение хеша приводят к ошибке.
func ValidateAuditV1Ack(raw []byte, expectedProducerID, expectedBatchID string, expected []AuditV1AckEvent) error {
	if !utf8.Valid(raw) {
		return errors.New("ack is not valid UTF-8")
	}
	rootVal, err := parseStrictJSON(raw)
	if err != nil {
		return fmt.Errorf("malformed ack JSON: %w", err)
	}
	env, ok := rootVal.(map[string]any)
	if !ok {
		return errors.New("ack must be a JSON object")
	}
	if err := requireExactKeys(env, []string{"version", "producer_id", "batch_id", "events"}); err != nil {
		return fmt.Errorf("ack envelope: %w", err)
	}
	if v, _ := env["version"].(string); v != AuditV1Version {
		return errors.New("ack unsupported version")
	}
	if p, _ := env["producer_id"].(string); p != expectedProducerID {
		return errors.New("ack producer_id mismatch")
	}
	if b, _ := env["batch_id"].(string); b != expectedBatchID {
		return errors.New("ack batch_id mismatch")
	}
	evList, ok := env["events"].([]any)
	if !ok || len(evList) != len(expected) {
		return errors.New("ack events count mismatch")
	}

	want := make(map[string]string, len(expected))
	for _, e := range expected {
		want[e.EventID] = e.PayloadHash
	}
	seen := make(map[string]bool, len(evList))
	for i, itemAny := range evList {
		item, ok := itemAny.(map[string]any)
		if !ok {
			return fmt.Errorf("ack events[%d] not object", i)
		}
		if err := requireExactKeys(item, []string{"event_id", "payload_hash"}); err != nil {
			return fmt.Errorf("ack events[%d]: %w", i, err)
		}
		eid, ok1 := item["event_id"].(string)
		ph, ok2 := item["payload_hash"].(string)
		if !ok1 || !ok2 {
			return fmt.Errorf("ack events[%d] invalid types", i)
		}
		if seen[eid] {
			return fmt.Errorf("ack duplicate event_id %s", eid)
		}
		seen[eid] = true
		expectedHash, exists := want[eid]
		if !exists {
			return fmt.Errorf("ack unexpected event_id %s", eid)
		}
		if expectedHash != ph {
			return fmt.Errorf("ack payload_hash mismatch for %s", eid)
		}
	}
	if len(seen) != len(want) {
		return errors.New("ack missing expected events")
	}
	return nil
}

var (
	auditRequiredStrings = map[string]bool{
		"occurred_at": true,
		"actor_id":    true,
		"agent_kind":  true,
		"session_id":  true,
		"phase":       true,
		"hook_event":  true,
		"decision":    true,
	}
	auditOptionalStrings = map[string]bool{
		"tool_name":      true,
		"reason":         true,
		"file_path":      true,
		"file_sha256":    true,
		"command_sha256": true,
	}
)

func validateAndCanonicalizePayload(payload map[string]any) (AuditEvent, []byte, error) {
	var ev AuditEvent
	if len(payload) == 0 {
		return ev, nil, errors.New("empty payload")
	}

	// Проверяем, что каждый ключ разрешен и не равен null.
	for k, v := range payload {
		if v == nil {
			return ev, nil, fmt.Errorf("null value not allowed for %q", k)
		}
		if k == "duration_ms" {
			continue
		}
		if !auditRequiredStrings[k] && !auditOptionalStrings[k] {
			return ev, nil, fmt.Errorf("unknown payload field %q", k)
		}
	}

	// Проверяем обязательные строки.
	for k := range auditRequiredStrings {
		rawVal, ok := payload[k]
		if !ok {
			return ev, nil, fmt.Errorf("missing required payload field %q", k)
		}
		s, ok := rawVal.(string)
		if !ok || s == "" {
			return ev, nil, fmt.Errorf("required field %q must be a non-empty string", k)
		}
		if !utf8.ValidString(s) {
			return ev, nil, fmt.Errorf("field %q contains invalid UTF-8", k)
		}
	}

	// Проверяем необязательные строки (если присутствуют, должны быть непустыми).
	for k := range auditOptionalStrings {
		rawVal, exists := payload[k]
		if !exists {
			continue
		}
		s, ok := rawVal.(string)
		if !ok || s == "" {
			return ev, nil, fmt.Errorf("optional field %q must be a non-empty string when present", k)
		}
		if !utf8.ValidString(s) {
			return ev, nil, fmt.Errorf("field %q contains invalid UTF-8", k)
		}
		if (k == "file_sha256" || k == "command_sha256") && !IsLowerHex64(s) {
			return ev, nil, fmt.Errorf("field %q must be 64 lowercase hex characters", k)
		}
	}

	// Проверяем целое duration_ms в диапазоне [0, 2^53 - 1].
	durRaw, ok := payload["duration_ms"]
	if !ok {
		return ev, nil, errors.New("missing required payload field duration_ms")
	}
	dur, err := parseExactInt64(durRaw)
	if err != nil || dur < 0 || dur > AuditV1MaxDurationMS {
		return ev, nil, errors.New("duration_ms must be an integer in [0, 9007199254740991]")
	}

	ts, err := validateAuditV1Timestamp(payload["occurred_at"].(string))
	if err != nil {
		return ev, nil, err
	}

	ev = AuditEvent{
		OccurredAt: ts,
		ActorID:    payload["actor_id"].(string),
		AgentKind:  payload["agent_kind"].(string),
		SessionID:  payload["session_id"].(string),
		Phase:      SDDPhase(payload["phase"].(string)),
		HookEvent:  payload["hook_event"].(string),
		Decision:   payload["decision"].(string),
		DurationMS: dur,
	}
	if s, ok := payload["tool_name"].(string); ok {
		ev.ToolName = s
	}
	if s, ok := payload["reason"].(string); ok {
		ev.Reason = s
	}
	if s, ok := payload["file_path"].(string); ok {
		ev.FilePath = s
	}
	if s, ok := payload["file_sha256"].(string); ok {
		ev.FileSHA256 = s
	}
	if s, ok := payload["command_sha256"].(string); ok {
		ev.CommandSHA256 = s
	}

	// Формируем канонические байты JSON по RFC 8785 JCS (отсортированные ключи, точное экранирование строк, целое duration_ms).
	keys := make([]string, 0, len(payload))
	for k := range payload {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		writeJCSString(&buf, k)
		buf.WriteByte(':')
		if k == "duration_ms" {
			buf.WriteString(strconv.FormatInt(dur, 10))
		} else {
			writeJCSString(&buf, payload[k].(string))
		}
	}
	buf.WriteByte('}')
	return ev, buf.Bytes(), nil
}

func writeJCSString(buf *bytes.Buffer, s string) {
	buf.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			buf.WriteString(`\"`)
		case '\\':
			buf.WriteString(`\\`)
		case '\b':
			buf.WriteString(`\b`)
		case '\f':
			buf.WriteString(`\f`)
		case '\n':
			buf.WriteString(`\n`)
		case '\r':
			buf.WriteString(`\r`)
		case '\t':
			buf.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(buf, `\u%04x`, r)
			} else {
				buf.WriteRune(r)
			}
		}
	}
	buf.WriteByte('"')
}

func parseExactInt64(v any) (int64, error) {
	switch n := v.(type) {
	case int64:
		return n, nil
	case int:
		return int64(n), nil
	case json.Number:
		s := n.String()
		if strings.ContainsAny(s, ".eE") {
			return 0, errors.New("floating point not permitted")
		}
		return strconv.ParseInt(s, 10, 64)
	default:
		return 0, errors.New("not an integer")
	}
}

func requireExactKeys(m map[string]any, allowed []string) error {
	allowedSet := make(map[string]bool, len(allowed))
	for _, k := range allowed {
		allowedSet[k] = true
		if _, ok := m[k]; !ok {
			return fmt.Errorf("missing required field %q", k)
		}
	}
	for k := range m {
		if !allowedSet[k] {
			return fmt.Errorf("unknown field %q", k)
		}
	}
	return nil
}

// parseStrictJSON декодирует JSON, отклоняя дублирующиеся имена полей объекта, хвостовые токены
// и одиночные суррогаты UTF-16 (которые encoding/json иначе молча заменяет на U+FFFD).
func parseStrictJSON(raw []byte) (any, error) {
	if containsInvalidSurrogateEscape(raw) {
		return nil, errors.New("invalid Unicode surrogate escape in JSON")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	val, err := parseStrictValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("trailing data after JSON value")
	}
	return val, nil
}

func parseStrictValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			obj := make(map[string]any)
			for dec.More() {
				keyTok, err := dec.Token()
				if err != nil {
					return nil, err
				}
				key, ok := keyTok.(string)
				if !ok {
					return nil, errors.New("object key must be string")
				}
				if _, dup := obj[key]; dup {
					return nil, fmt.Errorf("duplicate JSON member %q", key)
				}
				v, err := parseStrictValue(dec)
				if err != nil {
					return nil, err
				}
				obj[key] = v
			}
			end, err := dec.Token()
			if err != nil || end != json.Delim('}') {
				return nil, errors.New("unclosed JSON object")
			}
			return obj, nil
		case '[':
			var arr []any
			for dec.More() {
				v, err := parseStrictValue(dec)
				if err != nil {
					return nil, err
				}
				arr = append(arr, v)
			}
			end, err := dec.Token()
			if err != nil || end != json.Delim(']') {
				return nil, errors.New("unclosed JSON array")
			}
			return arr, nil
		default:
			return nil, fmt.Errorf("unexpected delimiter %v", t)
		}
	default:
		return t, nil
	}
}

// containsInvalidSurrogateEscape сканирует сырые JSON-строки на предмет непарных escape-последовательностей \uD800-\uDFFF.
func containsInvalidSurrogateEscape(raw []byte) bool {
	inStr := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if !inStr {
			if c == '"' {
				inStr = true
			}
			continue
		}
		if c == '"' {
			inStr = false
			continue
		}
		if c != '\\' {
			continue
		}
		if i+1 >= len(raw) {
			return true
		}
		next := raw[i+1]
		if next != 'u' {
			i++
			continue
		}
		if i+6 > len(raw) {
			return true
		}
		code, err := strconv.ParseUint(string(raw[i+2:i+6]), 16, 16)
		if err != nil {
			return true
		}
		i += 5
		if code >= 0xDC00 && code <= 0xDFFF {
			return true // одиночный младший суррогат
		}
		if code >= 0xD800 && code <= 0xDBFF {
			// Сразу за ним должен следовать \uDC00-\uDFFF.
			if i+7 > len(raw) || raw[i+1] != '\\' || raw[i+2] != 'u' {
				return true
			}
			low, err := strconv.ParseUint(string(raw[i+3:i+7]), 16, 16)
			if err != nil || low < 0xDC00 || low > 0xDFFF {
				return true
			}
			i += 6
		}
	}
	return false
}
