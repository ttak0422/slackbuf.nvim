package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestBrowserProfileIndex(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspaces")
	if got, err := profileIDs(root); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("missing index: %v %v", got, err)
	}
	if err := recordProfile(root, "../T1"); err == nil {
		t.Fatal("allowed traversal")
	}
	for _, id := range []string{"T2", "T1", "T2"} {
		if err := recordProfile(root, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "T1"), filepath.Join(root, "T3")); err != nil {
		t.Fatal(err)
	}
	got, err := profileIDs(root)
	if err != nil || !reflect.DeepEqual(got, []string{"T1", "T2"}) {
		t.Fatalf("profile index: %v %v", got, err)
	}
}
