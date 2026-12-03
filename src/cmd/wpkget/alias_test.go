package main

import "testing"

func TestParseRepoArgAlias(t *testing.T) {
	cases := []struct {
		arg       string
		wantRepo  string
		wantAlias string
		wantErr   bool
	}{
		{"deese/docview", "deese/docview", "", false},
		{"deese/docview:tdv", "deese/docview", "tdv", false},
		{"deese/docview:", "", "", true},
		{"deese/docview:a/b", "", "", true},
		{"https://github.com/deese/docview", "deese/docview", "", false},
	}
	for _, tc := range cases {
		spec, err := parseRepoArg(tc.arg, "")
		if (err != nil) != tc.wantErr {
			t.Errorf("parseRepoArg(%q) error = %v, wantErr %v", tc.arg, err, tc.wantErr)
			continue
		}
		if err == nil && (spec.repo != tc.wantRepo || spec.alias != tc.wantAlias) {
			t.Errorf("parseRepoArg(%q) = %q/%q, want %q/%q", tc.arg, spec.repo, spec.alias, tc.wantRepo, tc.wantAlias)
		}
	}
}
