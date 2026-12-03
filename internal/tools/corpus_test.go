package tools

import (
	"strings"
	"testing"
)

const testCorpusDir = "../../util/corpus"

func TestLoadCorpus(t *testing.T) {
	idx, err := LoadCorpus(testCorpusDir)
	if err != nil {
		t.Fatalf("load corpus: %v", err)
	}
	if len(idx.Commands) < 100 {
		t.Fatalf("expected many commands, got %d", len(idx.Commands))
	}
}

func TestFindCommandByName(t *testing.T) {
	idx, _ := LoadCorpus(testCorpusDir)
	if _, ok := idx.FindCommand("Get-Process"); !ok {
		t.Error("expected Get-Process to be found by name")
	}
}

func TestFindCommandByAlias(t *testing.T) {
	idx, _ := LoadCorpus(testCorpusDir)
	cmd, ok := idx.FindCommand("ls")
	if !ok || cmd.Name != "Get-ChildItem" {
		t.Errorf("expected ls -> Get-ChildItem, got ok=%v name=%q", ok, cmd.Name)
	}
}

func TestHasParam(t *testing.T) {
	idx, _ := LoadCorpus(testCorpusDir)
	cmd, _ := idx.FindCommand("Get-Process")
	if cmd.HasParam("Id") {
		// case-insensitive + alias check
	}
	if cmd.HasParam("Top") {
		t.Error("Get-Process should not have a -Top parameter")
	}
	if !cmd.HasParam("id") {
		t.Error("HasParam should be case-insensitive (id)")
	}
}

func TestSearchMatches(t *testing.T) {
	idx, _ := LoadCorpus(testCorpusDir)
	out := idx.Search("Get-Process")
	if !strings.Contains(out, "Get-Process") {
		t.Errorf("search Get-Process did not return it: %q", out)
	}
}

func TestSearchNoMatch(t *testing.T) {
	idx, _ := LoadCorpus(testCorpusDir)
	out := idx.Search("zzz-no-such-cmdlet-xyz")
	if !strings.Contains(out, "no matches") {
		t.Errorf("expected no-match message, got: %q", out)
	}
}

func TestClosestCommands(t *testing.T) {
	idx, _ := LoadCorpus(testCorpusDir)
	closest := idx.ClosestCommands("Get-Procresses", 3)
	if len(closest) == 0 {
		t.Fatal("expected closest commands")
	}
	if closest[0] != "Get-Process" {
		t.Errorf("expected Get-Process as closest, got %q", closest[0])
	}
}
