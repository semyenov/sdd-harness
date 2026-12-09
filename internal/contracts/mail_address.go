package contracts

import (
	"errors"
	"regexp"
	"strings"
)

// Константы почтовой адресации сообщений задач (From / To).
const (
	MailRecipientHuman  = "human"
	MailRecipientAgent  = "agent"
	MailRecipientTeam   = "team"
	MailRecipientSystem = "system"

	MailAddressTeamAll = "team@all"
	MailAddressSystem  = "system@ctx"
)

var (
	reValidMailAddress = regexp.MustCompile(`^[A-Za-z0-9._/@:-]{3,220}$`)
	reValidActorLocal  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
)

// ErrInvalidMailAddress возвращается при fail-closed проверке некорректного почтового адреса.
var ErrInvalidMailAddress = errors.New("invalid mail address")

// MailAddress представляет разобранный канонический почтовый адрес участника.
type MailAddress struct {
	Raw    string
	Kind   string // human | agent | team | system
	Local  string // actor_id | agent_kind | team | system
	Target string // human | worktree_key | actor_id | all | ctx
}

// String возвращает каноническое строковое представление адреса.
func (a MailAddress) String() string {
	return a.Raw
}

// IsZero сообщает, пустой ли адрес.
func (a MailAddress) IsZero() bool {
	return a.Raw == ""
}

// FormatHumanMailAddress формирует канонический адрес человека: <actor_id>@human.
func FormatHumanMailAddress(actorID string) string {
	actor := strings.TrimSpace(actorID)
	if !reValidActorLocal.MatchString(actor) {
		return ""
	}
	return actor + "@human"
}

// FormatAgentMailAddress формирует канонический адрес агента:
// <agent_kind>@<worktree_key>, с fallback на <agent_kind>@<actor_id>.
func FormatAgentMailAddress(agentKind, worktreeKey, actorID string) string {
	kind := SanitizeAgentKind(agentKind)
	if kind == "" {
		kind = "agent"
	}
	if wt := SanitizeWorktreeKey(worktreeKey); wt != "" {
		return kind + "@" + wt
	}
	actor := strings.TrimSpace(actorID)
	if reValidActorLocal.MatchString(actor) {
		return kind + "@" + actor
	}
	return ""
}

// NormalizeRecipientKind нормализует тип получателя в human|agent|team|system либо "".
func NormalizeRecipientKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case MailRecipientHuman:
		return MailRecipientHuman
	case MailRecipientAgent:
		return MailRecipientAgent
	case MailRecipientTeam:
		return MailRecipientTeam
	case MailRecipientSystem:
		return MailRecipientSystem
	default:
		return ""
	}
}

// ParseMailAddress разбирает и валидирует канонический почтовый адрес (fail-closed).
func ParseMailAddress(raw string) (MailAddress, error) {
	v := strings.TrimSpace(raw)
	if v == "" || strings.Contains(v, "..") || strings.Contains(v, "\\") || !reValidMailAddress.MatchString(v) {
		return MailAddress{}, ErrInvalidMailAddress
	}
	if strings.Count(v, "@") != 1 {
		return MailAddress{}, ErrInvalidMailAddress
	}
	local, target, _ := strings.Cut(v, "@")
	if local == "" || target == "" {
		return MailAddress{}, ErrInvalidMailAddress
	}
	if strings.HasPrefix(target, "/") || strings.HasPrefix(local, "/") {
		return MailAddress{}, ErrInvalidMailAddress
	}

	lowerLocal := strings.ToLower(local)
	lowerTarget := strings.ToLower(target)

	if lowerLocal == "team" && lowerTarget == "all" {
		return MailAddress{
			Raw:    MailAddressTeamAll,
			Kind:   MailRecipientTeam,
			Local:  "team",
			Target: "all",
		}, nil
	}
	if lowerLocal == "system" && lowerTarget == "ctx" {
		return MailAddress{
			Raw:    MailAddressSystem,
			Kind:   MailRecipientSystem,
			Local:  "system",
			Target: "ctx",
		}, nil
	}
	if lowerTarget == "human" {
		if !reValidActorLocal.MatchString(local) {
			return MailAddress{}, ErrInvalidMailAddress
		}
		return MailAddress{
			Raw:    local + "@human",
			Kind:   MailRecipientHuman,
			Local:  local,
			Target: "human",
		}, nil
	}

	agentKind := SanitizeAgentKind(local)
	if agentKind == "" {
		return MailAddress{}, ErrInvalidMailAddress
	}
	wtOrActor := SanitizeWorktreeKey(target)
	if wtOrActor == "" {
		return MailAddress{}, ErrInvalidMailAddress
	}
	return MailAddress{
		Raw:    agentKind + "@" + wtOrActor,
		Kind:   MailRecipientAgent,
		Local:  agentKind,
		Target: wtOrActor,
	}, nil
}

// NormalizeMailAddress возвращает канонический адрес или "", если строка невалидна.
func NormalizeMailAddress(raw string) string {
	parsed, err := ParseMailAddress(raw)
	if err != nil {
		return ""
	}
	return parsed.Raw
}

// EqualMailAddress сравнивает два адреса после нормализации (без учета регистра).
func EqualMailAddress(a, b string) bool {
	na := NormalizeMailAddress(a)
	nb := NormalizeMailAddress(b)
	if na == "" || nb == "" {
		return false
	}
	return strings.EqualFold(na, nb)
}

// DeriveTaskMessageAddresses детерминированно вычисляет from_address, to_address и recipient_kind
// для сообщений (включая исторические строки без заполненных адресных колонок).
func DeriveTaskMessageAddresses(
	authorKind, authorActorID, authorAgent, authorWorktreeKey string,
	recipientKind, recipientActorID, recipientAgentKind, recipientWorktreeKey string,
) (fromAddr, toAddr, normRecipientKind string) {
	switch NormalizeExecutorKind(authorKind) {
	case ExecutorSystem:
		fromAddr = MailAddressSystem
	case ExecutorAgent:
		fromAddr = FormatAgentMailAddress(authorAgent, authorWorktreeKey, authorActorID)
		if fromAddr == "" {
			fromAddr = MailAddressSystem
		}
	default:
		fromAddr = FormatHumanMailAddress(authorActorID)
		if fromAddr == "" {
			fromAddr = MailAddressSystem
		}
	}

	normRecipientKind = NormalizeRecipientKind(recipientKind)
	wt := SanitizeWorktreeKey(recipientWorktreeKey)
	if normRecipientKind == MailRecipientAgent || wt != "" {
		normRecipientKind = MailRecipientAgent
		toAddr = FormatAgentMailAddress(recipientAgentKind, wt, recipientActorID)
		if toAddr == "" {
			toAddr = MailAddressTeamAll
			normRecipientKind = MailRecipientTeam
		}
		return fromAddr, toAddr, normRecipientKind
	}
	if normRecipientKind == MailRecipientSystem {
		return fromAddr, MailAddressSystem, MailRecipientSystem
	}
	if normRecipientKind == MailRecipientTeam {
		return fromAddr, MailAddressTeamAll, MailRecipientTeam
	}
	if actor := strings.TrimSpace(recipientActorID); actor != "" {
		if addr := FormatHumanMailAddress(actor); addr != "" {
			return fromAddr, addr, MailRecipientHuman
		}
	}
	return fromAddr, MailAddressTeamAll, MailRecipientTeam
}
