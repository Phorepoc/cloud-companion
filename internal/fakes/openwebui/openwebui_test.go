// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package openwebui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFake(t *testing.T) {
	s := httptest.NewServer(New())
	defer s.Close()
	do := func(method, path, key, body string) (int, string) {
		req, _ := http.NewRequest(method, s.URL+path, strings.NewReader(body))
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if code, _ := do("GET", "/health", "", ""); code != 200 {
		t.Error("health")
	}
	if code, _ := do("GET", "/api/models", "sk-wrong", ""); code != 401 {
		t.Error("a wrong key was taken")
	}
	if code, b := do("GET", "/api/models", Key, ""); code != 200 || !strings.Contains(b, Model) {
		t.Errorf("models: %d %s", code, b)
	}
	code, b := do("POST", "/api/chat/completions", Key, `{"model":"`+Model+`","stream":true,"messages":[{"role":"user","content":"hi there"}]}`)
	if code != 200 || !strings.Contains(b, `"content":"there "`) || !strings.HasSuffix(b, "data: [DONE]\n\n") {
		t.Errorf("chat: %d %s", code, b)
	}
}
