package cloudflare

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestEmbed(t *testing.T) {
	other := errors.New("any other error")
	for _, test := range []struct {
		name   string
		status int
		reply  string
		want   [][]float32
		err    error
	}{
		{"fine", 200, `{"success": true, "errors": [], "result": {"shape": [2, 2], "data": [[1, 0.5], [0, 1]]}}`, [][]float32{{1, 0.5}, {0, 1}}, nil},
		{"used up", 429, `{"success": false, "errors": [{"code": 3036, "message": "used up"}]}`, nil, ErrUsedUp},
		{"busy", 429, `{"success": false, "errors": [{"code": 3040, "message": "later"}]}`, nil, ErrBusy},
		{"wrong token", 401, `{"success": false, "errors": [{"code": 10000, "message": "Authentication error"}]}`, nil, other},
		{"not JSON", 502, `<html>`, nil, other},
		{"a vector is missing", 200, `{"success": true, "result": {"data": [[1, 0.5]]}}`, nil, other},
		{"different lengths", 200, `{"success": true, "result": {"data": [[1, 0.5], [1]]}}`, nil, other},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct{ Text []string }
				json.NewDecoder(r.Body).Decode(&body)
				if r.URL.Path != "/accounts/acc/ai/run/@cf/baai/bge-m3" || r.Header.Get("Authorization") != "Bearer secret" || len(body.Text) != 2 {
					t.Errorf("wrong request: %s %v", r.URL.Path, body)
				}
				w.WriteHeader(test.status)
				io.WriteString(w, test.reply)
			}))
			defer server.Close()
			client := New("acc", "secret")
			client.URL = server.URL

			got, err := client.Embed(t.Context(), []string{"a", "b"})
			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("got %v, want %v", got, test.want)
			}
			if test.err == other {
				if err == nil || errors.Is(err, ErrUsedUp) || errors.Is(err, ErrBusy) {
					t.Errorf("got error %v, want another one", err)
				}
			} else if err != test.err {
				t.Errorf("got error %v, want %v", err, test.err)
			}
		})
	}
}

func TestAnswer(t *testing.T) {
	for _, test := range []struct {
		name, result, want string
		cut, fails         bool
	}{
		{"fine", `{"choices": [{"message": {"content": "Run it [1]."}, "finish_reason": "stop"}]}`, "Run it [1].", false, false},
		{"cut off", `{"choices": [{"message": {"content": "Run"}, "finish_reason": "length"}]}`, "Run", true, false},
		{"empty", `{"choices": [{"message": {"content": null}, "finish_reason": "stop"}]}`, "", false, true},
		{"no choice", `{"choices": []}`, "", false, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				io.WriteString(w, `{"success": true, "errors": [], "result": `+test.result+`}`)
			}))
			defer server.Close()
			client := New("acc", "secret")
			client.URL = server.URL
			got, cut, err := client.Answer(t.Context(), "rules", "question")
			if got != test.want || cut != test.cut || (err != nil) != test.fails {
				t.Errorf("got %q, %v, %v", got, cut, err)
			}
		})
	}
}
