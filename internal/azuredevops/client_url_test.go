package azuredevops

import (
	"strings"
	"testing"
)

func TestAPIURL(t *testing.T) {
	client := Client{Org: "org", Project: "project"}
	for _, tc := range []struct{ path, want string }{
		{"build/builds", "build/builds?api-version=7.1"},
		{"build/builds?$top=10", "build/builds?$top=10&api-version=7.1"},
		{"build/folders/x?api-version=7.1-preview.2", "build/folders/x?api-version=7.1-preview.2"},
	} {
		if got := client.apiURL(tc.path); !strings.HasSuffix(got, tc.want) {
			t.Errorf("got %q, want suffix %q", got, tc.want)
		}
	}
}
