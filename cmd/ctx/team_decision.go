package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

type TeamDecisionCmd struct {
	Snapshot string `help:"SHA-256 снимка, показанного доверенным клиентом"`
	TeamWorkflowReadCmd
	ReviewedProposal string `help:"ID уже утвержденного решения governance"`
	Signature        string `help:"Подпись решения от доверенного клиента"`
}

func (c *TeamDecisionCmd) Run(cli *CLI) error {
	path, err := c.path()
	if err != nil {
		return err
	}
	path += "/decision"
	method := "GET"
	var payload any
	if c.Snapshot != "" {
		if c.ReviewedProposal != "" || c.Signature == "" {
			return errors.New("для снимка требуется только подпись клиента")
		}
		method = "POST"
		path += "/confirm"
		payload = map[string]string{"snapshot": c.Snapshot, "signature": c.Signature}
	} else if c.ReviewedProposal != "" {
		method = "POST"
		if c.Signature == "" {
			return errors.New("ожидается подтверждение от доверенного клиента")
		}
		payload = map[string]string{"proposal": c.ReviewedProposal, "signature": c.Signature}
	} else if c.Signature != "" {
		return errors.New("для подписи нужен снимок или принятое решение")
	}
	client := cli.client()
	raw, err := client.DoJSON(context.Background(), method, path, payload)
	if err != nil {
		return err
	}
	if method == "GET" {
		var preview map[string]json.RawMessage
		if err := json.Unmarshal(raw, &preview); err != nil {
			return err
		}
		var shown string
		if err := json.Unmarshal(preview["text"], &shown); err != nil || shown == "" {
			return errors.New("реестр вернул пустой снимок решения")
		}
		id, err := uuid.Parse(c.ID)
		if err != nil {
			return err
		}
		reviewPath := "/reviews/" + id.String()
		if rawTask, tErr := client.DoJSON(context.Background(), "GET", "/api/v1/tasks/"+id.String(), nil); tErr == nil {
			var taskRec contracts.Task
			if json.Unmarshal(rawTask, &taskRec) == nil {
				leaf := strings.TrimSpace(taskRec.TicketKey)
				if leaf == "" {
					leaf = id.String()
				}
				if canon, cErr := contracts.URLProjectReview(strings.ToLower(strings.TrimSpace(taskRec.ProjectKey)), leaf); cErr == nil {
					reviewPath = canon
				}
			}
		}
		fullReviewURL, err := contracts.JoinBaseURL(client.BaseURL, fmt.Sprintf("%s?snapshot=%x", reviewPath, sha256.Sum256([]byte(shown))))
		if err != nil {
			return errors.New("некорректный адрес портала")
		}
		preview["review_url"], err = json.Marshal(fullReviewURL)
		if err != nil {
			return err
		}
		return json.NewEncoder(cli.stdout()).Encode(preview)
	}
	fmt.Fprintln(cli.stdout(), string(raw))
	return nil
}
