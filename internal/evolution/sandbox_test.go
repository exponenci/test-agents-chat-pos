package evolution

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfinedRejectsRootAndEscape(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "candidate")
	if err := os.Mkdir(child, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := confined(root, child); err != nil {
		t.Fatalf("child rejected: %v", err)
	}
	if _, _, err := confined(root, root); err == nil {
		t.Fatal("root must not be executable candidate")
	}
	if _, _, err := confined(root, t.TempDir()); err == nil {
		t.Fatal("escape must be rejected")
	}
}
