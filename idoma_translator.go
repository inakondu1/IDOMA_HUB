package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

type idomaTranslationRequest struct {
	Text           string `json:"text"`
	SourceLanguage string `json:"source_language"`
	TargetLanguage string `json:"target_language"`
}

type idomaTranslationResponse struct {
	Translation string `json:"translation"`
}

func idomaTranslatorConfigured() bool {
	return strings.TrimSpace(os.Getenv("IDOMA_TRANSLATOR_URL")) != ""
}

func translateWithIdomaModel(ctx context.Context, text string) (string, error) {
	endpoint := strings.TrimSpace(os.Getenv("IDOMA_TRANSLATOR_URL"))
	if endpoint == "" {
		return "", fmt.Errorf("IDOMA_TRANSLATOR_URL is not configured")
	}

	body, err := json.Marshal(idomaTranslationRequest{
		Text:           text,
		SourceLanguage: "eng_Latn",
		TargetLanguage: "idu_Latn",
	})
	if err != nil {
		return "", err
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 120 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("translator service returned %s", response.Status)
	}

	var result idomaTranslationResponse
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&result); err != nil {
		return "", err
	}
	result.Translation = strings.TrimSpace(result.Translation)
	if result.Translation == "" {
		return "", fmt.Errorf("translator service returned an empty translation")
	}

	return result.Translation, nil
}
