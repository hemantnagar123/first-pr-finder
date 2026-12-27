package claim

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestModelRead(t *testing.T) {
	tests := []struct {
		name, answer string
		status       int
		want         string
		wantError    string
	}{
		{"a label", `{"label":"asks"}`, 200, "asks", ""},
		{"cut off", `{"lab`, 200, "", "unreadable"},
		{"not on the list", `{"label":"maybe"}`, 200, "", "unknown label"},
		{"model missing", "", 404, "", "404"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var got struct {
					Messages []struct{ Content string }
				}
				json.NewDecoder(r.Body).Decode(&got)
				if len(got.Messages) != 2 || got.Messages[1].Content != "Writer: maintainer\nComment: all yours!\n\nLabel?" {
					t.Errorf("unexpected question: %+v", got.Messages)
				}
				w.WriteHeader(test.status)
				json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": test.answer}})
			}))
			defer server.Close()

			got, err := Model{URL: server.URL, Name: "test"}.Read(context.Background(), "> can I?\nAll   yours!", true)
			if got != test.want {
				t.Errorf("got %q, want %q", got, test.want)
			}
			if (err == nil) != (test.wantError == "") || err != nil && !strings.Contains(err.Error(), test.wantError) {
				t.Errorf("got error %v, want %q", err, test.wantError)
			}
		})
	}
}

func TestShorten(t *testing.T) {
	long := strings.Repeat("a", 600) + strings.Repeat("é", 200)
	if got := shorten(long); got != strings.Repeat("a", 500)+" ... "+strings.Repeat("é", 180) {
		t.Errorf("unexpected cut: %q", got)
	}
	if got := shorten(" two\n words "); got != "two words" {
		t.Errorf("got %q", got)
	}
}
