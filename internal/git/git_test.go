package git

import "testing"

func TestParseStatus(t *testing.T) {
	s := ParseStatus(`# branch.oid 0123456789abcdef
# branch.head main
# branch.upstream origin/main
# branch.ab +2 -3
1 .M N... 100644 100644 100644 a a README.md
2 R. N... 100644 100644 100644 a a R100 new	old
? untracked.txt
? other.txt`)
	if s.Branch != "main" || s.Upstream != "origin/main" || s.Ahead != 2 || s.Behind != 3 || s.Changed != 2 || s.Untracked != 2 {
		t.Fatalf("unexpected status %+v", s)
	}
	if d := ParseStatus("# branch.oid abc\n# branch.head (detached)"); !d.Detached() {
		t.Fatal("detached HEAD not detected")
	}
}

func TestNormalizeURL(t *testing.T) {
	same := []string{
		"git@gitlab.example.com:infra/wp.git",
		"ssh://git@gitlab.example.com/infra/wp",
		"ssh://git@gitlab.example.com:22/infra/wp.git",
		"https://gitlab.example.com/infra/wp.git/",
	}
	want := NormalizeURL(same[0])
	for _, u := range same[1:] {
		if got := NormalizeURL(u); got != want {
			t.Errorf("NormalizeURL(%q) = %q, want %q", u, got, want)
		}
	}
	if NormalizeURL("git@gitlab.example.com:infra/other.git") == want {
		t.Error("different repositories normalized to the same URL")
	}
}
