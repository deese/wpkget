package packages

import "testing"

func TestAliasedEntriesAreIndependent(t *testing.T) {
	l := &List{}
	l.Upsert("deese/docview", "", "", "", "v1", "", "", "", false)
	l.Upsert("deese/docview", "tdv", "", "", "v1", "", "", "", false)
	l.Upsert("deese/docview", "tdv", "", "", "v2", "", "", "", false)

	if len(l.Packages) != 2 {
		t.Fatalf("got %d entries, want 2", len(l.Packages))
	}
	if v := l.Get("deese/docview", "").Version; v != "v1" {
		t.Errorf("main entry version = %q, want v1", v)
	}
	if v := l.Get("deese/docview", "tdv").Version; v != "v2" {
		t.Errorf("tdv entry version = %q, want v2", v)
	}
	if !l.Remove("deese/docview", "tdv") || l.Get("deese/docview", "") == nil {
		t.Error("removing the alias must keep the main entry")
	}
}
