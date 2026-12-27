package claim

import "testing"

func TestRead(t *testing.T) {
	const maintainer, contributor = true, false
	tests := []struct {
		text       string
		maintainer bool
		want       meaning
	}{
		{"Working on this.", contributor, asks},
		{"I'm picking it up now and will send a PR.", contributor, asks},
		{"Taking the cache tests, one PR per file.", contributor, asks},
		{"I'd be happy to contribute a fix for this.", contributor, asks},
		{"I've opened #1187 for this.", contributor, asks},
		{"I can take a look at the logs if you share them.", contributor, nothing},
		{"The second node crashes after a restart.", contributor, nothing},
		{"I'll leave it for someone else, sorry!", contributor, givesUp},
		{"This one is yours, thanks!", maintainer, gives},
		{"This one is yours, thanks!", contributor, nothing},
		{"Would you like to send a fix?", maintainer, invites},
		{"I put this issue back in the pool.", maintainer, reopens},
	}
	for _, test := range tests {
		if got := read(clean(test.text), test.maintainer); got != test.want {
			t.Errorf("read(%q, maintainer %v) = %v, want %v", test.text, test.maintainer, got, test.want)
		}
	}
}
