// Package cloudflare uses the AI models that Cloudflare hosts. We are on the free
// plan, where a request over the daily limit fails instead of costing money.
package cloudflare

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// EmbeddingModel turns a text into a vector: numbers that stand for its meaning.
// Vectors from different models cannot be compared.
const EmbeddingModel = "@cf/baai/bge-m3"

// AnswerModel writes the answers for visitors. In our test it invented the fewest
// commands and always admitted it when the docs had no answer.
const AnswerModel = "@cf/zai-org/glm-4.7-flash"

// maxAnswer stops an answer that gets far too long, in tokens. It is well above
// what we ask for, because a stop can fall in the middle of a command.
const maxAnswer = 200

// MaxTexts is how many texts we send to Embed at once.
const MaxTexts = 20

var (
	// ErrUsedUp means that today's free use is gone. It starts again at 00:00 UTC.
	ErrUsedUp = errors.New("today's free AI limit is used up")
	// ErrBusy means that Cloudflare has no free machine right now.
	ErrBusy = errors.New("Cloudflare is busy")
)

type Client struct {
	URL     string
	account string
	token   string
	http    *http.Client
}

func New(account, token string) *Client {
	return &Client{
		URL:     "https://api.cloudflare.com/client/v4",
		account: account,
		token:   token,
		http:    &http.Client{Timeout: time.Minute},
	}
}

// Embed returns one vector for each text, in the same order.
func (c *Client) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	var result struct{ Data [][]float32 }
	if err := c.run(ctx, EmbeddingModel, map[string]any{"text": texts}, &result); err != nil {
		return nil, err
	}
	if len(result.Data) != len(texts) {
		return nil, fmt.Errorf("got %d vectors for %d texts", len(result.Data), len(texts))
	}
	for _, vector := range result.Data {
		if len(vector) == 0 || len(vector) != len(result.Data[0]) {
			return nil, errors.New("got vectors of different or no length")
		}
	}
	return result.Data, nil
}

// Answer lets the model answer a question by our rules. It also says whether the
// answer was cut off because it got too long.
func (c *Client) Answer(ctx context.Context, rules, question string) (answer string, cut bool, err error) {
	var result struct {
		Choices []struct {
			Message      struct{ Content string }
			FinishReason string `json:"finish_reason"`
		}
	}
	err = c.run(ctx, AnswerModel, map[string]any{
		"messages": []map[string]string{
			{"role": "system", "content": rules},
			{"role": "user", "content": question},
		},
		"max_tokens":           maxAnswer,
		"temperature":          0,
		"chat_template_kwargs": map[string]bool{"enable_thinking": false}, // it costs more and takes longer
	}, &result)
	if err != nil {
		return "", false, err
	}
	if len(result.Choices) == 0 || result.Choices[0].Message.Content == "" {
		return "", false, errors.New("got an empty answer")
	}
	return result.Choices[0].Message.Content, result.Choices[0].FinishReason == "length", nil
}

// run asks a model, and reads its answer into result.
func (c *Client) run(ctx context.Context, model string, input, result any) error {
	body, err := json.Marshal(input)
	if err != nil {
		return err
	}
	url := c.URL + "/accounts/" + c.account + "/ai/run/" + model
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("ask Cloudflare: %w", err)
	}
	defer resp.Body.Close()
	reply, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if err != nil {
		return fmt.Errorf("read Cloudflare's answer: %w", err)
	}

	var answer struct {
		Success bool
		Result  json.RawMessage
		Errors  []struct {
			Code    int
			Message string
		}
	}
	if err := json.Unmarshal(reply, &answer); err != nil {
		return fmt.Errorf("Cloudflare answered %d without JSON", resp.StatusCode)
	}
	// https://developers.cloudflare.com/workers-ai/platform/errors/
	for _, e := range answer.Errors {
		switch e.Code {
		case 3036:
			return ErrUsedUp
		case 3040:
			return ErrBusy
		}
	}
	if resp.StatusCode != http.StatusOK || !answer.Success {
		return fmt.Errorf("Cloudflare answered %d: %v", resp.StatusCode, answer.Errors)
	}
	if err := json.Unmarshal(answer.Result, result); err != nil {
		return fmt.Errorf("read Cloudflare's answer: %w", err)
	}
	return nil
}
