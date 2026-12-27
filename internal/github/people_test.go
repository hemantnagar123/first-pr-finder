package github

import "testing"

func TestIsBot(t *testing.T) {
	tests := map[string]bool{
		// Bots that use ordinary accounts.
		"k8s-ci-robot": true, "codecov-commenter": true, "coveralls": true,
		"istio-testing": true, "itxaka-agent": true,
		// People.
		"gmlewis": false, "abbott": false, "testing-tom": false, "agentsmith": false,
	}
	for login, want := range tests {
		if got := IsBot(&User{Login: login, Type: "User"}); got != want {
			t.Errorf("IsBot(%s) = %v, want %v", login, got, want)
		}
	}
	if !IsBot(nil) || !IsBot(&User{Login: "any", Type: "Bot"}) {
		t.Error("deleted accounts and GitHub's own bots must count as bots")
	}
}
