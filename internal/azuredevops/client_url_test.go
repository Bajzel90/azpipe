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

func TestAPIURLEncodesOrganizationAndProject(t *testing.T) {
	for _, tc := range []struct {
		name, org, project, want string
	}{
		{"spaces", "example org", "Team Project", "https://dev.azure.com/example%20org/Team%20Project/_apis/build/builds?api-version=7.1"},
		{"reserved characters", "example-org", "Team #1?", "https://dev.azure.com/example-org/Team%20%231%3F/_apis/build/builds?api-version=7.1"},
		{"unicode", "example-org", "Zespół", "https://dev.azure.com/example-org/Zesp%C3%B3%C5%82/_apis/build/builds?api-version=7.1"},
		{"literal percent", "example-org", "Team%20Project", "https://dev.azure.com/example-org/Team%2520Project/_apis/build/builds?api-version=7.1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := Client{Org: tc.org, Project: tc.project}
			if got := client.apiURL("build/builds"); got != tc.want {
				t.Fatalf("apiURL() = %q, want %q", got, tc.want)
			}
		})
	}
}
