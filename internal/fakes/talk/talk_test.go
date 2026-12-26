// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package talk

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTalk(t *testing.T) {
	s := httptest.NewServer(New())
	defer s.Close()
	post := func(path, body string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest("POST", s.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+Key)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	const q = `{"model":"small","messages":[{"role":"user","content":"Hello"}]}`
	post("/suite/next", `{"text":"busy","status":503}`)
	post("/suite/next", `{"text":"One two three","hold":5}`)
	if code, b := post("/v1/chat/completions", q); code != 503 || !strings.Contains(b, "busy") {
		t.Fatal(code, b)
	}
	post("/suite/go", `{}`)
	if _, b := post("/v1/chat/completions", q); !strings.Contains(b, "three") || !strings.HasSuffix(b, "[DONE]\n\n") {
		t.Fatal(b)
	}
	if _, b := post("/v1/chat/completions", q); !strings.Contains(b, "Hello") {
		t.Fatal(b)
	}
	post("/suite/next", `{"calls":[{"name":"look","args":{"at":"x"}}]}`)
	if _, b := post("/v1/chat/completions", q); !strings.Contains(b, `"arguments":"{\"at\":\"x\"}"`) || !strings.Contains(b, `"finish_reason":"tool_calls"`) {
		t.Fatal(b)
	}
	res, err := http.Get(s.URL + "/suite/asked")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if b, _ := io.ReadAll(res.Body); strings.Count(string(b), "Hello") != 4 {
		t.Fatal(string(b))
	}
}
