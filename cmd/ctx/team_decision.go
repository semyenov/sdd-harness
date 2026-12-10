package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"

	"github.com/google/uuid"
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
		base, err := url.Parse(client.BaseURL)
		if err != nil || base.Host == "" || (base.Scheme != "https" && base.Scheme != "http") {
			return errors.New("некорректный адрес портала")
		}
		id, err := uuid.Parse(c.ID)
		if err != nil {
			return err
		}
		link := url.URL{Scheme: base.Scheme, Host: base.Host, Path: "/reviews/" + id.String(), RawQuery: fmt.Sprintf("snapshot=%x", sha256.Sum256([]byte(shown)))}
		preview["review_url"], err = json.Marshal(link.String())
		if err != nil {
			return err
		}
		return json.NewEncoder(cli.stdout()).Encode(preview)
	}
	fmt.Fprintln(cli.stdout(), string(raw))
	return nil
}
