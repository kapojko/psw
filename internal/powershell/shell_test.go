package powershell

import "testing"

// TestShellResolution checks the D14 contract: pwsh preferred, warned 5.1 fallback.
func TestShellResolution(t *testing.T) {
	exe := Shell()
	if exe != "pwsh" && exe != "powershell" {
		t.Fatalf("unexpected shell %q", exe)
	}
	if exe == "pwsh" && ShellWarning() != "" {
		t.Errorf("warning must be empty when pwsh is available, got %q", ShellWarning())
	}
	if exe == "powershell" && ShellWarning() == "" {
		t.Error("fallback to 5.1 must carry a warning")
	}
}

// TestCheckSyntaxPS7Only is the D14 regression: PS7-only syntax (null-coalescing,
// ternary, pipeline chain) must parse when pwsh is the resolved shell — the 5.1
// parser would false-reject these correct commands.
func TestCheckSyntaxPS7Only(t *testing.T) {
	if Shell() != "pwsh" {
		t.Skip("pwsh not available; 5.1 fallback cannot parse PS7-only syntax")
	}
	ps7Only := []string{
		"$x = $null ?? 'default'",
		"$y = $true ? 'a' : 'b'",
		"Get-ChildItem && Get-Location",
	}
	for _, cmd := range ps7Only {
		if ok, errs := CheckSyntax(cmd); !ok {
			t.Errorf("PS7-only syntax rejected: %s: %v", cmd, errs)
		}
	}
	// 5.1-style code must keep working under pwsh (superset).
	if ok, errs := CheckSyntax("Get-ChildItem -File | Where-Object { $_.Length -gt 1MB }"); !ok {
		t.Errorf("5.1-style syntax rejected under pwsh: %v", errs)
	}
}
