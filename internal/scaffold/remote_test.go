package scaffold

import "testing"

func TestIsRemoteAndName(t *testing.T) {
	cases := []struct {
		src    string
		remote bool
		name   string
	}{
		{"chart", false, ""},
		{"./tpl/chart", false, ""},
		{"/abs/chart", false, ""},
		{"~/tpl/chart", false, ""},
		{"git@gitlab.example.com:group/templates.git//chart?ref=v1.2.0", true, "chart"},
		{"git@gitlab.example.com:group/helm-chart.git", true, "helm-chart"},
		{"git::https://gitlab.example.com/group/chart.git?ref=main", true, "chart"},
		{"github.com/org/templates//terraform", true, "terraform"},
		{"https://example.com/templates.tar.gz//deploy", true, "deploy"},
		{"git::file:///srv/templates.git//a/go?ref=abc", true, "go"},
	}
	for _, c := range cases {
		if got := IsRemote(c.src); got != c.remote {
			t.Errorf("IsRemote(%q) = %v", c.src, got)
		}
		if c.remote {
			if got := (RemoteSpec{Src: c.src}).Name(); got != c.name {
				t.Errorf("Name(%q) = %q, want %q", c.src, got, c.name)
			}
		}
	}
}
