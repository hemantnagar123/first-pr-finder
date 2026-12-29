package github

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestLFXProjects(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"data": {"repository": {"object": {"entries": [
			{"name": "README.md", "object": {}},
			{"name": "2025", "object": {"entries": [
				{"object": {"entries": [
					{"name": "README.md", "object": {"text": "- Upstream Issue: https://github.com/Helm/helm/issues/12 and https://github.com/cncf/mentoring/issues/1"}},
					{"name": "project_ideas.md", "object": {"text": "https://github.com/only/idea/issues/5"}}]}},
				{"object": {"entries": [
					{"name": "selected_projects.md", "object": {"text": "https://github.com/helm/helm/pull/9, https://github.com/etcd-io/etcd/discussions/3, https://github.com/not/this"}}]}}]}},
			{"name": "2027", "object": {"entries": [
				{"object": {"entries": [{"name": "README.md", "object": {"text": "Status: Planning"}}]}}]}}]}}}}`)
	}))
	defer server.Close()
	client := New("token")
	client.URL = server.URL

	got, err := client.LFXProjects(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := map[int][]string{2025: {"etcd-io/etcd", "helm/helm"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
