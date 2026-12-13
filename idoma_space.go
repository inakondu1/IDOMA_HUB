package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const idomaSpaceBaseURL = "https://emoduh-idoma-translator.hf.space"

type idomaSpaceJoinResponse struct {
	EventID string `json:"event_id"`
}

type idomaSpaceEvent struct {
	Msg     string `json:"msg"`
	Success *bool  `json:"success"`
	Output  struct {
		Data []json.RawMessage `json:"data"`
	} `json:"output"`
}

func idomaSpaceConfigured() bool {
	return strings.TrimSpace(os.Getenv("HF_TOKEN")) != ""
}

func newIdomaSpaceSessionHash() (string, error) {
	randomBytes := make([]byte, 16)
	if _, err := rand.Read(randomBytes); err != nil {
		return "", err
	}
	randomBytes[6] = (randomBytes[6] & 0x0f) | 0x40
	randomBytes[8] = (randomBytes[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x",
		randomBytes[0:4], randomBytes[4:6], randomBytes[6:8],
		randomBytes[8:10], randomBytes[10:16]), nil
}

func idomaSpaceResponseError(response *http.Response) string {
	body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
	return strings.TrimSpace(string(body))
}

func translateEnglishToIdomaWithSpace(text string) (string, error) {
	token := strings.TrimSpace(os.Getenv("HF_TOKEN"))
	if token == "" {
		return "", fmt.Errorf("HF_TOKEN is not configured")
	}

	text = strings.TrimSpace(text)
	if text == "" {
		return "", fmt.Errorf("translation text is empty")
	}
	if len([]rune(text)) > 4000 {
		return "", fmt.Errorf("translation text exceeds 4000 characters")
	}

	sessionHash, err := newIdomaSpaceSessionHash()
	if err != nil {
		return "", err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 125 * time.Second}

	payload, err := json.Marshal(struct {
		Data        []string `json:"data"`
		FunctionID  int      `json:"fn_index"`
		SessionHash string   `json:"session_hash"`
	}{
		Data:        []string{text},
		FunctionID:  0,
		SessionHash: sessionHash,
	})
	if err != nil {
		return "", err
	}

	joinRequest, err := http.NewRequestWithContext(
		ctx, http.MethodPost,
		idomaSpaceBaseURL+"/gradio_api/queue/join",
		bytes.NewReader(payload),
	)
	if err != nil {
		return "", err
	}
	joinRequest.Header.Set("Content-Type", "application/json")
	joinRequest.Header.Set("X-HF-Authorization", "Bearer "+token)

	joinResponse, err := client.Do(joinRequest)
	if err != nil {
		return "", err
	}
	defer joinResponse.Body.Close()
	if joinResponse.StatusCode != http.StatusOK {
		return "", fmt.Errorf("translator queue returned %s: %s",
			joinResponse.Status, idomaSpaceResponseError(joinResponse))
	}

	var joined idomaSpaceJoinResponse
	if err := json.NewDecoder(io.LimitReader(joinResponse.Body, 1<<20)).Decode(&joined); err != nil {
		return "", err
	}
	if joined.EventID == "" {
		return "", fmt.Errorf("translator queue returned no event ID")
	}

	streamURL := idomaSpaceBaseURL +
		"/gradio_api/queue/data?session_hash=" + url.QueryEscape(sessionHash)
	streamRequest, err := http.NewRequestWithContext(ctx, http.MethodGet, streamURL, nil)
	if err != nil {
		return "", err
	}
	streamRequest.Header.Set("Accept", "text/event-stream")
	streamRequest.Header.Set("X-HF-Authorization", "Bearer "+token)

	streamResponse, err := client.Do(streamRequest)
	if err != nil {
		return "", err
	}
	defer streamResponse.Body.Close()
	if streamResponse.StatusCode != http.StatusOK {
		return "", fmt.Errorf("translator stream returned %s: %s",
			streamResponse.Status, idomaSpaceResponseError(streamResponse))
	}

	scanner := bufio.NewScanner(streamResponse.Body)
	scanner.Buffer(make([]byte, 4096), 2<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}

		eventData := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		var event idomaSpaceEvent
		if err := json.Unmarshal([]byte(eventData), &event); err != nil {
			continue
		}

		if event.Msg == "queue_full" || event.Msg == "unexpected_error" {
			return "", fmt.Errorf("translator Space reported %s", event.Msg)
		}
		if event.Msg != "process_completed" {
			continue
		}
		if event.Success != nil && !*event.Success {
			return "", fmt.Errorf("translator Space could not complete the translation")
		}
		if len(event.Output.Data) == 0 {
			return "", fmt.Errorf("translator Space returned no translation")
		}

		var translation string
		if err := json.Unmarshal(event.Output.Data[0], &translation); err != nil {
			return "", err
		}
		translation = strings.TrimSpace(translation)
		if translation == "" {
			return "", fmt.Errorf("translator Space returned an empty translation")
		}
		return translation, nil
	}

	if err := scanner.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf("translator stream ended before completion")
}
