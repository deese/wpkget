package install

import (
	"errors"
	"testing"

	"github.com/deese/wpkget/src/internal/asset"
	"github.com/deese/wpkget/src/internal/github"
)

func TestSelectAssetAlias(t *testing.T) {
	assets := []github.Asset{
		{Name: "docview-v0.3.3-windows-amd64.exe"},
		{Name: "docview-v0.3.3-windows-amd64.zip"},
		{Name: "tdv-v0.3.3-windows-amd64.exe"},
		{Name: "tdv-v0.3.3-linux-amd64.tar.gz"},
		{Name: "SHA256SUMS.txt"},
	}

	got, err := selectAsset(Options{Repo: "deese/docview", Alias: "TDV"}, assets)
	if err != nil {
		t.Fatalf("selectAsset: %v", err)
	}
	if got.Name != "tdv-v0.3.3-windows-amd64.exe" && got.Name != "tdv-v0.3.3-linux-amd64.tar.gz" {
		t.Errorf("alias picked %q, want a tdv asset", got.Name)
	}

	// An explicit match wins over the alias hint.
	got, err = selectAsset(Options{Repo: "deese/docview", Alias: "tdv", Match: "docview-*.zip"}, assets)
	if err != nil || got.Name != "docview-v0.3.3-windows-amd64.zip" {
		t.Errorf("match override = %v, %v", got, err)
	}

	// An alias that names nothing must not fall back to another tool.
	_, err = selectAsset(Options{Repo: "deese/docview", Alias: "nope"}, assets)
	if !errors.Is(err, asset.ErrNoAsset) {
		t.Errorf("unknown alias error = %v, want ErrNoAsset", err)
	}
}

func TestToolName(t *testing.T) {
	if got := toolName(Options{Repo: "deese/docview"}); got != "docview" {
		t.Errorf("toolName without alias = %q", got)
	}
	if got := toolName(Options{Repo: "deese/docview", Alias: "tdv"}); got != "tdv" {
		t.Errorf("toolName with alias = %q", got)
	}
}
