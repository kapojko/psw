// Command bench measures a local OpenAI-compatible server on psw-like prompts.
//
// It uses psw's real system prompt and response parser, streams the answer, and records per prompt:
// time to first token, time until </command> closes (when the command becomes runnable), total time,
// server-side token counts and rates, the extracted command/explanation, and the reasoning text when
// the model's chat template emits it separately.
//
// Two profiles (see util/README.md):
//
//	quality: -thinking on  -temp 1.0 -top-p 0.95 -top-k 20 -presence 1.0 -max-tokens 2048
//	speed:   -thinking off -temp 0   (the configuration you would actually ship)
//
//	go run ./util/bench -base http://127.0.0.1:8082 -label probe-4b-arc -limit 3
//
// Quality is not judged here: util/validate.ps1 checks syntax + cmdlet/parameter existence, and a
// human reviews semantics.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kapojko/psw/internal/prompt"
)

type testCase struct {
	ID     string `json:"id"`
	Lang   string `json:"lang"`
	Prompt string `json:"prompt"`
}

type result struct {
	ID          string `json:"id"`
	Lang        string `json:"lang"`
	Label       string `json:"label"`
	Prompt      string `json:"prompt"`
	Command     string `json:"command"`
	Explanation string `json:"explanation"`
	Raw         string `json:"raw"`
	Reasoning   string `json:"reasoning,omitempty"`
	// seconds, wall clock from request start
	FirstTokenSec   float64 `json:"first_token_sec"`
	CommandCloseSec float64 `json:"command_close_sec"`
	TotalSec        float64 `json:"total_sec"`
	// server-reported
	PromptN      int     `json:"prompt_n"`
	PromptMS     float64 `json:"prompt_ms"`
	PredictedN   int     `json:"predicted_n"`
	PredictedMS  float64 `json:"predicted_ms"`
	PromptPerSec float64 `json:"prompt_per_sec"`
	PredPerSec   float64 `json:"pred_per_sec"`
	Error        string  `json:"error,omitempty"`
}

type chatRequest struct {
	Model             string         `json:"model"`
	Messages          []chatMessage  `json:"messages"`
	Stream            bool           `json:"stream"`
	Temp              float64        `json:"temperature"`
	MaxTok            int            `json:"max_tokens"`
	TopP              float64        `json:"top_p"`
	TopK              int            `json:"top_k"`
	MinP              float64        `json:"min_p"`
	Presence          float64        `json:"presence_penalty"`
	Seed              int            `json:"seed"`
	ChatTemplateKw    map[string]any `json:"chat_template_kwargs,omitempty"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type streamChunk struct {
	Choices []struct {
		Delta struct {
			Content   string `json:"content"`
			Reasoning string `json:"reasoning_content"`
		} `json:"delta"`
	} `json:"choices"`
	Timings *struct {
		PromptN     int     `json:"prompt_n"`
		PromptMS    float64 `json:"prompt_ms"`
		PredictedN  int     `json:"predicted_n"`
		PredictedMS float64 `json:"predicted_ms"`
	} `json:"timings"`
}

func main() {
	base := flag.String("base", "http://127.0.0.1:8082", "server base URL")
	label := flag.String("label", "local", "label for this run (engine/model/profile)")
	model := flag.String("model", "local", "model name sent in the request")
	promptsPath := flag.String("prompts", "util/prompts.jsonl", "prompts jsonl")
	outPath := flag.String("out", "", "results jsonl (default util/results/<label>.jsonl)")
	maxTok := flag.Int("max-tokens", 2048, "max_tokens (thinking needs room: the card suggests >= 8192 for long answers)")
	temp := flag.Float64("temp", 1.0, "temperature")
	topP := flag.Float64("top-p", 0.95, "top_p")
	topK := flag.Int("top-k", 20, "top_k")
	minP := flag.Float64("min-p", 0, "min_p")
	presence := flag.Float64("presence", 1.0, "presence_penalty")
	seed := flag.Int("seed", 42, "sampler seed")
	thinking := flag.String("thinking", "on", "on|off: pass enable_thinking=false when off")
	limit := flag.Int("limit", 0, "only the first N prompts (0 = all)")
	ids := flag.String("ids", "", "comma-separated prompt ids to run (overrides -limit)")
	timeout := flag.Duration("timeout", 600*time.Second, "per-request timeout")
	flag.Parse()

	if *outPath == "" {
		*outPath = filepath.Join("util", "results", *label+".jsonl")
	}
	if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil {
		fail(err)
	}

	cases, err := loadPrompts(*promptsPath)
	if err != nil {
		fail(err)
	}
	cases = filterCases(cases, *ids, *limit)

	out, err := os.Create(*outPath)
	if err != nil {
		fail(err)
	}
	defer out.Close()

	client := &http.Client{Timeout: *timeout}
	fmt.Printf("label=%s thinking=%s temp=%.2f top_p=%.2f max_tokens=%d prompts=%d\n\n",
		*label, *thinking, *temp, *topP, *maxTok, len(cases))
	fmt.Printf("%-18s %-3s %8s %8s %8s %6s %8s\n", "id", "ln", "first", "</cmd>", "total", "toks", "tok/s")

	var sumFirst, sumCmd, sumTotal float64
	var sumToks int64
	ok := 0
	for _, c := range cases {
		r := run(client, *base, *model, *label, c, chatOpts{
			maxTok: *maxTok, temp: *temp, topP: *topP, topK: *topK, minP: *minP,
			presence: *presence, seed: *seed, thinking: *thinking,
		})
		if r.Error != "" {
			fmt.Printf("%-18s %-3s  ERROR: %s\n", c.ID, c.Lang, r.Error)
		} else {
			ok++
			sumFirst += r.FirstTokenSec
			sumCmd += r.CommandCloseSec
			sumTotal += r.TotalSec
			sumToks += int64(r.PredictedN)
			fmt.Printf("%-18s %-3s %7.2fs %7.2fs %7.2fs %6d %8.1f\n",
				c.ID, c.Lang, r.FirstTokenSec, r.CommandCloseSec, r.TotalSec, r.PredictedN, r.PredPerSec)
		}
		b, _ := json.Marshal(r)
		out.Write(append(b, '\n'))
	}
	if ok > 0 {
		fmt.Printf("\n%-18s %-3s %7.2fs %7.2fs %7.2fs %6.1f\n", "MEAN", "",
			sumFirst/float64(ok), sumCmd/float64(ok), sumTotal/float64(ok), float64(sumToks)/float64(ok))
	}
	fmt.Printf("results: %s\n", *outPath)
}

type chatOpts struct {
	maxTok             int
	temp, topP, minP   float64
	topK               int
	presence           float64
	seed               int
	thinking           string
}

func loadPrompts(path string) ([]testCase, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var cases []testCase
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var c testCase
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			return nil, fmt.Errorf("%s: %w", line, err)
		}
		cases = append(cases, c)
	}
	return cases, sc.Err()
}

func filterCases(cases []testCase, ids string, limit int) []testCase {
	if ids != "" {
		want := map[string]bool{}
		for _, s := range strings.Split(ids, ",") {
			want[strings.TrimSpace(s)] = true
		}
		var out []testCase
		for _, c := range cases {
			if want[c.ID] {
				out = append(out, c)
			}
		}
		return out
	}
	if limit > 0 && limit < len(cases) {
		return cases[:limit]
	}
	return cases
}

func run(client *http.Client, base, model, label string, c testCase, o chatOpts) result {
	r := result{ID: c.ID, Lang: c.Lang, Label: label, Prompt: c.Prompt}

	msgs := prompt.BuildMessages(c.Prompt)
	req := chatRequest{
		Model:    model,
		Stream:   true,
		Temp:     o.temp,
		MaxTok:   o.maxTok,
		TopP:     o.topP,
		TopK:     o.topK,
		MinP:     o.minP,
		Presence: o.presence,
		Seed:     o.seed,
		Messages: make([]chatMessage, len(msgs)),
	}
	if o.thinking == "off" {
		req.ChatTemplateKw = map[string]any{"enable_thinking": false}
	}
	for i, m := range msgs {
		req.Messages[i] = chatMessage{Role: m.Role, Content: m.Content}
	}
	body, _ := json.Marshal(req)

	start := time.Now()
	httpReq, err := http.NewRequest(http.MethodPost, strings.TrimRight(base, "/")+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		r.Error = err.Error()
		return r
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(httpReq)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		r.Error = fmt.Sprintf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
		return r
	}

	var sb, rb strings.Builder
	first := 0.0
	closed := 0.0
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<22)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		payload := strings.TrimPrefix(line, "data: ")
		if payload == "[DONE]" {
			break
		}
		var ch streamChunk
		if err := json.Unmarshal([]byte(payload), &ch); err != nil {
			continue
		}
		if ch.Timings != nil {
			r.PromptN = ch.Timings.PromptN
			r.PromptMS = ch.Timings.PromptMS
			r.PredictedN = ch.Timings.PredictedN
			r.PredictedMS = ch.Timings.PredictedMS
			if ch.Timings.PromptMS > 0 {
				r.PromptPerSec = float64(ch.Timings.PromptN) / (ch.Timings.PromptMS / 1000)
			}
			if ch.Timings.PredictedMS > 0 {
				r.PredPerSec = float64(ch.Timings.PredictedN) / (ch.Timings.PredictedMS / 1000)
			}
		}
		for _, ch2 := range ch.Choices {
			if ch2.Delta.Reasoning != "" && rb.Len() < 20000 {
				rb.WriteString(ch2.Delta.Reasoning)
			}
			if ch2.Delta.Content == "" {
				continue
			}
			if first == 0 {
				first = time.Since(start).Seconds()
			}
			sb.WriteString(ch2.Delta.Content)
			if closed == 0 && strings.Contains(sb.String(), "</command>") {
				closed = time.Since(start).Seconds()
			}
		}
	}
	r.TotalSec = time.Since(start).Seconds()
	r.FirstTokenSec = first
	r.CommandCloseSec = closed
	r.Raw = sb.String()
	r.Reasoning = rb.String()
	r.Command, r.Explanation = prompt.ParseResponse(r.Raw)
	return r
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}
