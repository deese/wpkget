package main

import (
	"strings"
	"testing"

	"github.com/deese/wpkget/src/internal/packages"
)

func TestExportListRoundTrip(t *testing.T) {
	entries := []packages.Entry{
		{Repo: "junegunn/fzf", Version: "0.57.0"},
		{Repo: "BurntSushi/ripgrep", Version: "14.1.1", Match: "*windows msvc*.zip", BinaryName: "rg"},
		{Repo: "neovim/neovim", Version: "v0.10.4", All: true},
		{Repo: "deese/docview", Alias: "tdv", Version: "1.0.0"},
		{Repo: "sysinternals/autoruns", Provider: "sysinternals", Version: "v14"},
		{Repo: "group/sub/project", Provider: "gitlab", Host: "git.example.com", Version: "v1"},
	}
	list, warnings := exportList(entries)
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	items, err := parseInstallList(strings.NewReader(list), "")
	if err != nil {
		t.Fatalf("exported list does not parse: %v\n%s", err, list)
	}
	want := []installItem{
		{arg: "junegunn/fzf"},
		{arg: "BurntSushi/ripgrep", match: "*windows msvc*.zip", binaryName: "rg"},
		{arg: "neovim/neovim", all: true},
		{arg: "deese/docview:tdv"},
		{arg: "sysinternals/autoruns", provider: "sysinternals"},
		{arg: "https://git.example.com/group/sub/project"},
	}
	if len(items) != len(want) {
		t.Fatalf("got %d items, want %d:\n%s", len(items), len(want), list)
	}
	for i := range want {
		if items[i] != want[i] {
			t.Errorf("item %d = %+v, want %+v", i, items[i], want[i])
		}
	}
}

func TestExportListWarnings(t *testing.T) {
	no := false
	entries := []packages.Entry{
		{Repo: "a/b", Version: "1", BinDir: `D:\x`, KeepVersion: true, PreferZip: &no, MinReleaseAge: "24h"},
		{Repo: "g/p", Alias: "t", Provider: "gitlab", Host: "git.example.com", Version: "1"},
		{Repo: "c/d", Version: "1", Match: `a"b`},
	}
	list, warnings := exportList(entries)
	if len(warnings) != 3 {
		t.Fatalf("got %d warnings, want 3: %v", len(warnings), warnings)
	}
	if !strings.Contains(warnings[0], "bin_dir, keep_version, prefer_zip, min_release_age") {
		t.Errorf("warning 0 = %q", warnings[0])
	}
	if strings.Contains(list, "g/p") || strings.Contains(list, "c/d") {
		t.Errorf("unrepresentable entries must be skipped:\n%s", list)
	}
}
